package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestInputModesFollowFocus(t *testing.T) {
	m, a, b := regressionMux(t)
	a.installModeTracking()
	b.installModeTracking()
	set := func(p *pane, text string) {
		for _, c := range []byte(text) {
			if _, err := p.emu.Write([]byte{c}); err != nil {
				t.Fatal(err)
			}
		}
		p.version.Add(1)
	}
	on := "\x1b[?2004h\x1b[?1h"
	check := func(want string) {
		t.Helper()
		if out := m.render(); !strings.Contains(out, want) {
			t.Fatalf("missing %q in frame %q", want, out)
		}
		if m.render() != "" {
			t.Fatal("mode re-sent for unchanged frame")
		}
	}
	set(a, on)
	check(resetInputModes)
	m.hotkey('\t')
	check(on)
	m.hotkey('?')
	check(resetInputModes)
	m.input([]byte{' '})
	check(on)
	m.hotkey('\t')
	check(resetInputModes)
	set(b, on)
	check(on)
	set(b, resetInputModes)
	check(resetInputModes)
}

func TestPasteFramingAcrossEveryReadBoundary(t *testing.T) {
	m, _, p := regressionMux(t)
	data := []byte("\x1b[200~Đường A\r\n\x02q\x02c\x02x\x1b[20\x1b[201~")
	for split := 0; split <= len(data); split++ {
		var got bytes.Buffer
		for _, part := range [][]byte{data[:split], data[split:]} {
			if m.input(part) {
				t.Fatal("pasted detach interpreted as key")
			}
			for len(p.input) > 0 {
				got.Write(<-p.input)
			}
		}
		if m.paste.inside || m.prefix || !bytes.Equal(got.Bytes(), data) {
			t.Fatalf("paste split at %d", split)
		}
	}
	if !m.input([]byte{2, 'q'}) {
		t.Fatal("normal detach after paste failed")
	}
}

func TestKeyboardBackpressureReleasesMux(t *testing.T) {
	m, _, p := regressionMux(t)
	p.send([]byte("1"))
	p.send([]byte("2"))
	done := make(chan bool, 1)
	m.mu.Lock()
	go func() { defer m.mu.Unlock(); done <- m.input([]byte("3")) }()
	deadline := time.Now().Add(time.Second)
	for !m.mu.TryLock() {
		if time.Now().After(deadline) {
			t.Fatal("queue wait blocked status/stop")
		}
		time.Sleep(time.Millisecond)
	}
	if string(<-p.input) != "1" {
		t.Fatal("head lost")
	}
	m.mu.Unlock()
	select {
	case quit := <-done:
		if quit {
			t.Fatal("detached under pressure")
		}
	case <-time.After(time.Second):
		t.Fatal("input did not recover")
	}
	if len(p.input) != 2 || string(<-p.input) != "2" || string(<-p.input) != "3" {
		t.Fatal("input dropped or reordered")
	}
	p.send([]byte("1"))
	p.send([]byte("2"))
	if !errors.Is(p.waitInput([]byte("3"), time.Millisecond), errInputStalled) {
		t.Fatal("no stall notice")
	}
	close(p.done)
	if !errors.Is(p.waitInput([]byte("3"), time.Second), io.ErrClosedPipe) {
		t.Fatal("stop failed to cancel blocked input")
	}
	m.inputHalted = true
	if m.input([]byte("untrusted tail\r")) || !m.input([]byte{2, 'q'}) {
		t.Fatal("stall must honor detach only")
	}
}
