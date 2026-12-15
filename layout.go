package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Saved layouts contain geometry and focus *only*, never a command, path,
// transcript, credential or environment. Explicit restore opens fresh shells
// in the current directory, never resumes arbitrary programs from disk.
type layoutFile struct {
	Version, Active int
	Spaces          []layoutSpace
}
type layoutSpace struct {
	Active int
	Tabs   []layoutTab
}
type layoutTab struct {
	Active int
	Zoom   bool
	Root   *layoutNode
}
type layoutNode struct {
	Ratio int
	Side  bool
	A, B  *layoutNode
}

func (n *node) shape() *layoutNode {
	if n.p != nil {
		return &layoutNode{}
	}
	return &layoutNode{n.ratio, n.side, n.a.shape(), n.b.shape()}
}
func (m *mux) layoutFile() layoutFile {
	out := layoutFile{Version: 1, Active: m.index}
	for _, w := range m.spaces {
		lw := layoutSpace{Active: w.index}
		for _, t := range w.tabs {
			lw.Tabs = append(lw.Tabs, layoutTab{slices.Index(t.root.panes(), t.focus), t.zoom, t.root.shape()})
		}
		out.Spaces = append(out.Spaces, lw)
	}
	return out
}
func (m *mux) saveLayout() error {
	path, e := stateDir()
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(path, "layout-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	e = json.NewEncoder(tmp).Encode(m.layoutFile())
	if err := tmp.Close(); err != nil {
		return err
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), filepath.Join(path, "layout.json"))
}
func (n *layoutNode) count(depth int) int {
	if n == nil || depth > maxPanes {
		return -1
	}
	if n.A == nil && n.B == nil && n.Ratio == 0 {
		return 1
	}
	if n.Ratio < 20 || n.Ratio > 80 {
		return -1
	}
	a, b := n.A.count(depth+1), n.B.count(depth+1)
	if a < 1 || b < 1 {
		return -1
	}
	return a + b
}
func (f layoutFile) valid() bool {
	if f.Version != 1 || f.Active < 0 || f.Active >= len(f.Spaces) {
		return false
	}
	total := 0
	for _, w := range f.Spaces {
		if w.Active < 0 || w.Active >= len(w.Tabs) {
			return false
		}
		for _, t := range w.Tabs {
			n := t.Root.count(0)
			if n < 1 || t.Active < 0 || t.Active >= n {
				return false
			}
			total += n
		}
	}
	return total > 0 && total <= maxPanes
}
func (m *mux) restore(cwd string) error {
	if m.current() != nil {
		return errors.New("existing session: attach with roy tui; restore only starts a new session")
	}
	where, err := stateDir()
	if err != nil {
		return err
	}
	file, err := os.Open(filepath.Join(where, "layout.json"))
	if err != nil {
		return errors.New("no saved layout; use Ctrl+B s in a session")
	}
	defer file.Close()
	var f layoutFile
	decoder := json.NewDecoder(io.LimitReader(file, 65536))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&f) != nil || !f.valid() {
		return errors.New("invalid geometry; no shells started")
	}
	launched := []*pane{}
	var fill func(n *layoutNode) (*node, error)
	fill = func(n *layoutNode) (*node, error) {
		if n.Ratio == 0 {
			p, e := openPane(fmt.Sprintf("P%d", len(launched)+1), "shell", cwd, nil, 80, 24, m.notify)
			if e != nil {
				return nil, e
			}
			launched = append(launched, p)
			return &node{p: p}, nil
		}
		a, e := fill(n.A)
		if e != nil {
			return nil, e
		}
		b, e := fill(n.B)
		return &node{a: a, b: b, ratio: n.Ratio, side: n.Side}, e
	}
	var spaces []*space
	nextTab := 0
	for i, lw := range f.Spaces {
		w := &space{id: fmt.Sprintf("W%d", i+1), index: lw.Active}
		for _, lt := range lw.Tabs {
			n, e := fill(lt.Root)
			if e != nil {
				for _, p := range launched {
					go p.stop()
				}
				return e
			}
			nextTab++
			w.tabs = append(w.tabs, &tab{id: fmt.Sprintf("T%d", nextTab), root: n, focus: n.panes()[lt.Active], zoom: lt.Zoom})
		}
		spaces = append(spaces, w)
	}
	m.spaces, m.index = spaces, f.Active
	m.nextPane, m.nextSpace, m.nextTab = len(launched), len(spaces), nextTab
	m.reflow()
	return nil
}

func (m *mux) move(key byte) {
	t := m.current()
	if t == nil {
		return
	}
	all := m.tiles()
	var from tile
	for _, v := range all {
		if v.p == t.focus {
			from = v
		}
	}
	best := int(^uint(0) >> 1)
	for _, v := range all {
		if v.p == from.p {
			continue
		}
		dx, dy := (2*v.x+v.w)-(2*from.x+from.w), (2*v.y+v.h)-(2*from.y+from.h)
		overlap := max(from.y, v.y) < min(from.y+from.h, v.y+v.h)
		if key == 'j' || key == 'k' {
			dx, dy = dy, dx
			overlap = max(from.x, v.x) < min(from.x+from.w, v.x+v.w)
		}
		if key == 'h' || key == 'k' {
			dx = -dx
		}
		if dx <= 0 {
			continue
		}
		score := dx*dx + dy*dy
		if !overlap {
			score += 1000000
		}
		if score < best {
			best = score
			t.focus = v.p
		}
	}
}
func (m *mux) switchTo(id string) bool {
	for i, w := range m.spaces {
		for j, t := range w.tabs {
			for _, p := range t.root.panes() {
				if strings.EqualFold(id, p.id) {
					m.index = i
					w.index = j
					t.focus = p
					m.reflow()
					return true
				}
			}
		}
	}
	return false
}
