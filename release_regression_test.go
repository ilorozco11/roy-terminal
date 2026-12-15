package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	pty "github.com/aymanbagabas/go-pty"
	vt "github.com/charmbracelet/x/vt"
)

// A deterministic PTY stream: no installed shell, network, accounts or real home.
type regressionStream struct {
	pty.Pty
	r                      io.Reader
	width, height, resizes int
}

func (s *regressionStream) Read(b []byte) (int, error) { return s.r.Read(b) }
func (s *regressionStream) Resize(w, h int) error      { s.width, s.height = w, h; s.resizes++; return nil }

func regressionMux(t *testing.T) (*mux, *pane, *pane) {
	t.Helper()
	m := &mux{width: 81, height: 12, dirty: make(chan struct{}, 1)}
	makePane := func(id string) *pane {
		p := &pane{id: id, provider: "shell", cwd: "private-project-name", pt: &regressionStream{}, emu: vt.NewEmulator(80, 24), notify: m.notify, input: make(chan []byte, 2), done: make(chan struct{})}
		p.emu.SetScrollbackSize(300)
		p.version.Store(1)
		t.Cleanup(func() { _ = p.emu.Close() })
		return p
	}
	a, b := makePane("P1"), makePane("P2")
	split := &node{a: &node{p: a}, b: &node{p: b}, side: true, ratio: 50}
	m.spaces = []*space{{id: "W1", tabs: []*tab{{id: "T1", root: split, focus: b}}}}
	m.reflow()
	return m, a, b
}

func TestRegressionUTF8RenderAndClipping(t *testing.T) {
	_, p, _ := regressionMux(t)
	// The byte boundary is inside the three-byte Vietnamese letter, not a rune boundary.
	raw := []byte("Ở Dĩ An 🌱 漢")
	for _, v := range [][]byte{raw[:1], raw[1:2], raw[2:]} {
		if _, err := p.emu.Write(v); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.TrimRight(renderLine(p, 0, 40), " "); got != string(raw) {
		t.Fatalf("split UTF-8: %q", got)
	}
	if _, err := p.emu.Write([]byte("\r\nA漢B\r\ne\u0301👩‍💻!")); err != nil {
		t.Fatal(err)
	}
	if got := renderLine(p, 1, 2); got != "A " {
		t.Fatalf("partial wide cell: %q", got)
	}
	if got := renderLine(p, 1, 4); got != "A漢B" {
		t.Fatalf("full wide cell: %q", got)
	}
	if got := strings.TrimRight(renderLine(p, 2, 40), " "); got != "e\u0301👩‍💻!" || !utf8.ValidString(got) {
		t.Fatalf("combined graphemes: %q", got)
	}
}

func TestRegressionResizeCollapseRecover(t *testing.T) {
	m, a, b := regressionMux(t)
	pt := b.pt.(*regressionStream)
	n := pt.resizes
	m.resize(81, 12)
	if pt.resizes != n || pt.width != 40 || pt.height != 9 {
		t.Fatal("redundant resize, or chrome dimensions included")
	}
	m.resize(2, 1)
	if v := m.tiles(); len(v) != 1 || v[0].p != b || pt.width != 10 || pt.height != 3 {
		t.Fatal("small terminal lost focus or minimum size")
	}
	m.resize(81, 12)
	if len(m.tiles()) != 2 || m.current().focus != b || a.emu.Width() != 40 || b.emu.Height() != 9 || pt.width != 40 {
		t.Fatal("split not restored after resize")
	}
	m.hotkey('z')
	if len(m.tiles()) != 1 || pt.width != 81 {
		t.Fatal("zoom")
	}
	m.hotkey('z')
	if len(m.tiles()) != 2 || pt.width != 40 {
		t.Fatal("unzoom")
	}
}

func TestRegressionLayoutNeverOverwritesLiveSession(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	m, _, p := regressionMux(t)
	if _, err := p.emu.Write([]byte("do-not-persist-this")); err != nil {
		t.Fatal(err)
	}
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	m.hotkey('z')
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".roy-terminal", "native", "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved layoutFile
	if json.Unmarshal(data, &saved) != nil || !saved.valid() || !reflect.DeepEqual(saved, m.layoutFile()) {
		t.Fatal("focus, zoom or split geometry changed")
	}
	for _, v := range []string{"private-project-name", "do-not-persist-this", "shell", "P2"} {
		if bytes.Contains(data, []byte(v)) {
			t.Fatal("layout contains private session state")
		}
	}
	if !m.input([]byte{2, 'q'}) {
		t.Fatal("expected detach")
	}
	if err := m.restore(root); err == nil {
		t.Fatal("restore would replace a live session")
	}
	if !m.switchTo("P2") || m.current().focus != p || !strings.Contains(m.render(), "do-not-persist-this") {
		t.Fatal("return to the live pane lost screen state")
	}
}

func TestRegressionOutputBurstKeepsTailBounded(t *testing.T) {
	m, _, p := regressionMux(t)
	const marker = "last-visible-message"
	p.pt.(*regressionStream).r = io.MultiReader(strings.NewReader(strings.Repeat("line-1234567890\r\n", 16384)), strings.NewReader(marker))
	p.readOutput()
	if p.emu.ScrollbackLen() != 300 || len(m.dirty) != 1 {
		t.Fatalf("scrollback=%d redraw backlog=%d", p.emu.ScrollbackLen(), len(m.dirty))
	}
	if !strings.Contains(m.render(), marker) || m.render() != "" {
		t.Fatal("lost end of stream or re-rendered idle screen")
	}
}

func TestRegressionInputQueueOwnershipAndBackpressure(t *testing.T) {
	_, p, _ := regressionMux(t)
	b := []byte("first")
	if p.send(b) != nil || p.send([]byte("second")) != nil {
		t.Fatal("queue fill")
	}
	b[0] = 'x'
	if p.send([]byte("overflow")) == nil {
		t.Fatal("busy queue silently accepted data")
	}
	if string(<-p.input) != "first" || string(<-p.input) != "second" {
		t.Fatal("reordered or aliased input")
	}
	if p.send([]byte("again")) != nil || string(<-p.input) != "again" {
		t.Fatal("queue did not recover")
	}
	p.closed.Store(true)
	if p.send([]byte("dead")) == nil {
		t.Fatal("input accepted after exit")
	}
}
