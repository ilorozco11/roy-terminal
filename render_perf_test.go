package main

import (
	"strings"
	"testing"
)

func renderAndDrain(m *mux) string {
	out := m.render()
	select {
	case <-m.dirty:
	default:
	}
	return out
}

func TestHiddenOutputRetainedWithoutWakeups(t *testing.T) {
	m, a, b := regressionMux(t)
	m.spaces[0].tabs = []*tab{
		{id: "T1", root: &node{p: a}, focus: a},
		{id: "T2", root: &node{p: b}, focus: b},
	}
	m.reflow()
	renderAndDrain(m)
	// Exercise the actual read loop. Count notify calls, not channel depth:
	// the single-slot dirty channel could otherwise mask redundant wakeups.
	wakes := 0
	b.notify = func() { wakes++; m.notify() }
	version := b.version.Load()
	b.pt = &regressionStream{r: strings.NewReader(strings.Repeat("background\r", 8192) + "hidden-tail")}
	b.readOutput()
	if wakes != 0 || b.version.Load() <= version+1 || m.rows()[1].Status != "output" || m.render() != "" {
		t.Fatalf("hidden wakes=%d version=%d rows=%+v", wakes, b.version.Load(), m.rows())
	}
	m.hotkey('n')
	got := renderAndDrain(m)
	if !strings.Contains(got, "hidden-tail") || !strings.Contains(got, "[T2]") {
		t.Fatalf("reveal missed the hidden output: %q", got)
	}
	b.outputReady()
	if wakes != 1 || m.render() != "" {
		t.Fatal("visible output must wake without re-emitting identical content")
	}
}

func TestRepaintVisibilityZoomAndHub(t *testing.T) {
	m, a, b := regressionMux(t)
	m.hotkey('z')
	renderAndDrain(m)
	a.outputReady()
	if len(m.dirty) != 0 {
		t.Fatal("zoomed-out pane woke renderer")
	}
	m.hotkey('z')
	renderAndDrain(m)
	a.outputReady()
	if len(m.dirty) != 1 {
		t.Fatal("visible but unfocused pane suppressed")
	}
	m.picker = &picker{}
	m.screen = nil
	m.buildPicker()
	renderAndDrain(m)
	a.outputReady()
	b.emu.Write([]byte("under-hub"))
	b.outputReady()
	if len(m.dirty) != 0 {
		t.Fatal("background output woke Hub")
	}
	m.picker.message = "updated"
	m.notify()
	if len(m.dirty) != 1 || !strings.Contains(renderAndDrain(m), "updated") {
		t.Fatal("Hub refresh suppressed")
	}
	m.closePicker()
	if !strings.Contains(m.render(), "under-hub") {
		t.Fatal("lost output behind Hub")
	}
}

func TestRenderCacheInvalidation(t *testing.T) {
	m, a, _ := regressionMux(t)
	a.emu.Write([]byte("first\r\n\x1b[31mDĩ An\x1b[0m"))
	if got := m.render(); !strings.Contains(got, "first") || !strings.Contains(got, "Dĩ An") {
		t.Fatalf("bad initial frame: %q", got)
	}
	a.emu.Write([]byte("\x1b[1;1Hnext!"))
	a.outputReady()
	if got := m.render(); !strings.Contains(got, "next!") || strings.Contains(got, "Dĩ An") || strings.Contains(got, "shell") {
		t.Fatalf("bad single-line delta: %q", got)
	}
	m.prefix = true
	if !strings.Contains(m.render(), "a Claude") {
		t.Fatal("missed prefix")
	}
	m.prefix = false
	m.note = "new message"
	if !strings.Contains(m.render(), "new message") {
		t.Fatal("missed note")
	}
	a.writeFailed = make(chan struct{})
	close(a.writeFailed)
	a.version.Add(1)
	if !strings.Contains(m.render(), "input failed") {
		t.Fatal("missed write failure")
	}
	a.closed.Store(true)
	a.version.Add(1)
	if !strings.Contains(m.render(), "exited") {
		t.Fatal("missed exit")
	}
}
