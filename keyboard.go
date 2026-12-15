package main

import (
	"errors"
	"io"
	"strings"
	"time"
)

var errInputBusy = errors.New("pane input busy")
var errInputStalled = errors.New("input stalled")

// The client loop serializes keyboard events. Under pressure, wait rather
// than dropping a block and then forwarding the rest of a command. While
// waiting, status, shutdown and PTY output must be able to make progress.
// The bounded request channel then applies backpressure to the socket.
func (m *mux) sendKeys(p *pane, data []byte) error {
	if err := p.send(data); err != errInputBusy {
		return err
	}
	m.mu.Unlock()
	err := p.waitInput(data, 15*time.Second)
	m.mu.Lock()
	if err == errInputStalled {
		m.inputHalted = true
		m.notify()
	}
	return err
}

func (p *pane) waitInput(data []byte, limit time.Duration) error {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case p.input <- append([]byte(nil), data...):
		return nil
	case <-p.done:
		return io.ErrClosedPipe
	case <-p.writeFailed:
		return io.ErrClosedPipe
	case <-timer.C:
		return errInputStalled
	}
}

const resetInputModes = "\x1b[?2004l\x1b[?1l"

type inputModes struct {
	bracketed, appCursor bool
}

// Only these two known modes are synthesized; never forward raw child
// escapes to the host. A full repaint re-establishes modes after switching
// panes, picker/help screens and reconnects, even when the child is idle.
func (f *frame) projectModes(out *strings.Builder, m *mux) {
	var next inputModes
	if m.picker == nil && !m.help && !m.inputHalted {
		p := m.current().focus
		if !p.closed.Load() {
			p.mu.Lock()
			next = p.keyboardModes()
			p.mu.Unlock()
		}
	}
	if !f.modesKnown || f.modes.bracketed != next.bracketed {
		if next.bracketed {
			out.WriteString("\x1b[?2004h")
		} else {
			out.WriteString("\x1b[?2004l")
		}
	}
	if !f.modesKnown || f.modes.appCursor != next.appCursor {
		if next.appCursor {
			out.WriteString("\x1b[?1h")
		} else {
			out.WriteString("\x1b[?1l")
		}
	}
	f.modesKnown, f.modes = true, next
}

// Markers may span any number of IPC reads. Track only the matched byte
// count, not the payload. Ordinary Esc/arrows need no lookahead or timer.
type pasteState struct {
	inside  bool
	matched int
}

func (s *pasteState) prefixIndex(data []byte) int {
	for i, b := range data {
		if !s.inside && b == 2 {
			s.matched = 0
			return i
		}
		marker := "\x1b[200~"
		if s.inside {
			marker = "\x1b[201~"
		}
		if b == marker[s.matched] {
			s.matched++
			if s.matched == len(marker) {
				s.inside = !s.inside
				s.matched = 0
			}
		} else if b == 27 {
			s.matched = 1
		} else {
			s.matched = 0
		}
	}
	return -1
}
