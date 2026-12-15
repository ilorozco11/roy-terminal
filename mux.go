package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

type rect struct{ x, y, w, h int }
type node struct {
	p     *pane
	a, b  *node
	side  bool
	ratio int
}
type tab struct {
	id    string
	root  *node
	focus *pane
	zoom  bool
}
type space struct {
	id    string
	tabs  []*tab
	index int
}
type mux struct {
	mu                                  sync.Mutex
	spaces                              []*space
	index, nextPane, nextTab, nextSpace int
	width, height                       int
	attached, closing                   bool
	dirty                               chan struct{}
	prefix, help                        bool
	paste                               pasteState
	inputHalted                         bool
	offset                              int
	frozen                              []string
	note                                string
	screen                              *frame
	picker                              *picker
	probeBusy, codexBusy                bool
}
type tile struct {
	rect
	p *pane
}

const maxPanes = 32

func (m *mux) notify() {
	select {
	case m.dirty <- struct{}{}:
	default:
	}
}
func (m *mux) current() *tab {
	if len(m.spaces) == 0 {
		return nil
	}
	w := m.spaces[m.index]
	return w.tabs[w.index]
}
func (n *node) panes() []*pane {
	if n.p != nil {
		return []*pane{n.p}
	}
	return append(n.a.panes(), n.b.panes()...)
}
func (n *node) find(p *pane) *node {
	if n == nil || n.p == p {
		return n
	}
	if a := n.a.find(p); a != nil {
		return a
	}
	return n.b.find(p)
}
func (n *node) remove(p *pane) *node {
	if n.p != nil {
		if n.p == p {
			return nil
		}
		return n
	}
	n.a = n.a.remove(p)
	n.b = n.b.remove(p)
	if n.a == nil {
		return n.b
	}
	if n.b == nil {
		return n.a
	}
	return n
}
func (n *node) grow(p *pane, step int) bool {
	if n.p != nil {
		return false
	}
	if n.a.p == p {
		n.ratio = max(20, min(80, n.ratio+step))
		return true
	}
	if n.b.p == p {
		n.ratio = max(20, min(80, n.ratio-step))
		return true
	}
	return n.a.grow(p, step) || n.b.grow(p, step)
}
func (n *node) layout(box rect, out *[]tile) bool {
	if box.w < 8 || box.h < 3 {
		return false
	}
	if n.p != nil {
		*out = append(*out, tile{box, n.p})
		return true
	}
	a, b := box, box
	if n.side {
		a.w = (box.w - 1) * n.ratio / 100
		b.x += a.w + 1
		b.w -= a.w + 1
	} else {
		a.h = box.h * n.ratio / 100
		b.y += a.h
		b.h -= a.h
	}
	return n.a.layout(a, out) && n.b.layout(b, out)
}
func (m *mux) tiles() []tile {
	t := m.current()
	if t == nil {
		return nil
	}
	box := rect{1, 2, m.width, m.height - 2}
	var out []tile
	if !t.zoom && t.root.layout(box, &out) {
		return out
	}
	return []tile{{box, t.focus}}
}
func (m *mux) reflow() {
	m.offset, m.frozen = 0, nil
	const warning = "Pane resize failed; ^B z to retry"
	if m.note == warning {
		m.note = ""
	}
	for _, v := range m.tiles() {
		if !v.p.resize(v.w, v.h-1) {
			m.note = warning
		}
	}
	m.screen = nil
	m.notify()
}
func (m *mux) resize(w, h int) {
	m.width = max(10, min(360, w))
	m.height = max(6, min(120, h))
	m.reflow()
}
func (m *mux) rows() []SessionRow {
	var rows []SessionRow
	for _, w := range m.spaces {
		for _, t := range w.tabs {
			for _, p := range t.root.panes() {
				rows = append(rows, SessionRow{ID: p.id, Provider: p.provider, Status: p.status(), Workspace: w.id, Tab: t.id, Active: m.current() == t && p == t.focus})
			}
		}
	}
	return rows
}
func (m *mux) add(kind byte, provider, cwd string, args []string) error {
	return m.launch(kind, provider, cwd, args, "")
}

// Called with the mux lock. Codex resume requires an unambiguous launch;
// fresh tabs and explicit pane focus do not depend on a thread ID.
func (m *mux) launch(kind byte, provider, cwd string, args []string, sid string) error {
	sid, short, args, err := launchIdentity(provider, args, sid)
	if err != nil {
		return err
	}
	if provider == "codex" && len(args) != 0 && m.hasLiveCodex() {
		return errors.New("cannot verify active Codex thread; use roy status then roy focus with a pane ID, or finish managed Codex sessions before resuming")
	}
	if p, conflict := m.owner(provider, sid, short); conflict {
		return errors.New("conflicting session IDs; use Session Hub")
	} else if p != nil {
		if p.cwd != cwd {
			return errors.New("session already open in another project; use Session Hub")
		}
		m.switchTo(p.id)
		return nil
	}
	if len(m.rows()) >= maxPanes {
		return fmt.Errorf("maximum %d panes", maxPanes)
	}
	if len(m.spaces) == 0 {
		kind = 'N'
	}
	if kind == 'v' || kind == '-' {
		t := m.current()
		for _, v := range m.tiles() {
			if v.p == t.focus && ((kind == 'v' && v.w < 17) || (kind == '-' && v.h < 6)) {
				return errors.New("split needs more room")
			}
		}
	}
	id := fmt.Sprintf("P%d", m.nextPane+1)
	p, e := openPane(id, provider, cwd, args, m.width, m.height-3, m.notify)
	if e != nil {
		return e
	}
	p.nativeID, p.shortID = sid, short
	m.nextPane++
	if kind == 'N' {
		m.nextSpace++
		m.spaces = append(m.spaces, &space{id: fmt.Sprintf("W%d", m.nextSpace)})
		m.index = len(m.spaces) - 1
	}
	if kind == 'N' || kind == 'c' {
		w := m.spaces[m.index]
		m.nextTab++
		t := &tab{id: fmt.Sprintf("T%d", m.nextTab), root: &node{p: p}, focus: p}
		w.tabs = append(w.tabs, t)
		w.index = len(w.tabs) - 1
	} else {
		t := m.current()
		n := t.root.find(t.focus)
		*n = node{a: &node{p: t.focus}, b: &node{p: p}, side: kind == 'v', ratio: 50}
		t.focus = p
		t.zoom = false
	}
	m.reflow()
	return nil
}
func (m *mux) remove() {
	t := m.current()
	p := t.focus
	go p.stop()
	if t.root = t.root.remove(p); t.root != nil {
		t.focus = t.root.panes()[0]
		t.zoom = false
	} else {
		w := m.spaces[m.index]
		w.tabs = slices.Delete(w.tabs, w.index, w.index+1)
		if len(w.tabs) == 0 {
			m.spaces = slices.Delete(m.spaces, m.index, m.index+1)
			m.index = max(0, min(m.index, len(m.spaces)-1))
		} else {
			w.index = min(w.index, len(w.tabs)-1)
		}
	}
	m.reflow()
}

func (m *mux) message(err error) {
	if err != nil {
		m.note = err.Error()
	}
	m.notify()
}
func (m *mux) hotkey(key byte) bool {
	t := m.current()
	w := m.spaces[m.index]
	p := t.focus
	m.note = ""
	switch key {
	case 'q', 'Q', 'd':
		return true
	case 2:
		m.message(m.sendKeys(p, []byte{2}))
		return false
	case 'g':
		m.openPicker()
		return false
	case '?':
		m.help = !m.help
	case 'v', '-', 'c', 'N':
		m.message(m.add(key, "shell", p.cwd, nil))
		return false
	case 'a', 'o':
		provider := "claude"
		if key == 'o' {
			provider = "codex"
		}
		if _, err := checkedPath(p.cwd); err != nil {
			m.message(errors.New("Launch directory changed; use ^B g then C or O"))
			return false
		}
		m.note = "Launch dir (not shell cd): " + safe(p.cwd) + "  | ^B g: choose project"
		m.message(m.add('c', provider, p.cwd, nil))
		return false
	case 'w':
		m.index = (m.index + 1) % len(m.spaces)
	case 'n', 'p':
		delta := 1
		if key == 'p' {
			delta = -1
		}
		w.index = (w.index + delta + len(w.tabs)) % len(w.tabs)
	case 's':
		m.note = "Layout saved; roy restore opens fresh shells"
		m.message(m.saveLayout())
		return false
	case 'h', 'j', 'k', 'l':
		m.move(key)
	case '\t':
		all := t.root.panes()
		t.focus = all[(slices.Index(all, p)+1)%len(all)]
	case 'z':
		t.zoom = !t.zoom
	case 'x':
		m.remove()
		return m.current() == nil
	case '+', '=':
		t.root.grow(p, 10)
	case '_':
		t.root.grow(p, -10)
	case '[', ']':
		p.mu.Lock()
		h := p.emu.Height()
		if key == '[' && m.frozen == nil && p.emu.ScrollbackLen() > 0 {
			// Freeze at most one pane's bounded history and viewport so ongoing
			// child output cannot move the lines under the reader.
			n := p.emu.ScrollbackLen()
			m.frozen = make([]string, n+h)
			for i := range m.frozen {
				m.frozen[i] = renderLine(p, i-n, p.emu.Width())
			}
		}
		n := len(m.frozen) - h
		p.mu.Unlock()
		step := max(1, h/2) // never skip rows in a short, vertically split pane
		if key == ']' {
			step = -step
		}
		m.offset = max(0, min(n, m.offset+step))
		if m.offset == 0 {
			m.frozen = nil
		}
		m.screen = nil
		m.notify()
		return false
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		if index := int(key - '1'); index < len(w.tabs) {
			w.index = index
		}
	default:
		m.note = "Ctrl+B ?  shortcuts"
	}
	m.reflow()
	return false
}

// input runs in the sole client loop with m.mu held.
func (m *mux) input(data []byte) bool {
	for len(data) > 0 {
		if m.inputHalted {
			// After an explicit stall do not deliver a suffix to a partial command.
			// Reattach to inspect the child before sending any more input.
			for _, ch := range data {
				if m.prefix && ch == 'q' {
					return true
				}
				m.prefix = ch == 2
			}
			return false
		}
		if m.picker != nil {
			return m.pickerInput(data)
		}
		if m.help {
			m.help = false
			m.screen = nil
			m.notify()
			return false
		}
		if m.prefix {
			m.prefix = false
			if m.hotkey(data[0]) {
				return true
			}
			data = data[1:]
			continue
		}
		idx := m.paste.prefixIndex(data)
		ordinary := data
		if idx >= 0 {
			ordinary = data[:idx]
		}
		if len(ordinary) > 0 {
			if m.offset != 0 || m.note != "" {
				m.offset, m.frozen = 0, nil
				m.note = ""
				m.screen = nil
				m.notify()
			}
			if err := m.sendKeys(m.current().focus, ordinary); err != nil {
				m.message(err)
				return false
			}
		}
		if idx < 0 {
			return false
		}
		data = data[idx+1:]
		m.prefix = true
		m.notify()
	}
	return false
}
func (m *mux) heading() string {
	var b strings.Builder
	w := m.spaces[m.index]
	fmt.Fprintf(&b, " ROY  %s/%d  ", w.id, len(m.spaces))
	for i, t := range w.tabs {
		if i == w.index {
			fmt.Fprintf(&b, " [%s] ", t.id)
		} else {
			fmt.Fprintf(&b, " %s ", t.id)
		}
	}
	if m.current().zoom {
		b.WriteString("  ZOOM")
	}
	if m.offset > 0 {
		fmt.Fprintf(&b, "  SCROLL %d", m.offset)
	}
	return b.String()
}
