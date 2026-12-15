package main

import (
	"testing"
	"time"

	"roy-terminal/internal/pty"
	"roy-terminal/internal/vt"
)

type drainingStream struct {
	pty.Pty
	begun  chan struct{}
	closed chan struct{}
}

func (d *drainingStream) BeginOutputDrain() { close(d.begun) }
func (d *drainingStream) Close() error      { close(d.closed); return nil }

func TestPaneOutputDrain(t *testing.T) {
	for _, how := range []string{"eof", "stop", "deadline"} {
		t.Run(how, func(t *testing.T) {
			d := &drainingStream{begun: make(chan struct{}), closed: make(chan struct{})}
			p := &pane{pt: d, done: make(chan struct{}), emu: vt.NewEmulator(80, 24)}
			p.closed.Store(true)
			defer p.stop()
			readDone, returned := make(chan struct{}), make(chan struct{})
			budget := time.Minute
			if how == "deadline" {
				budget = 20 * time.Millisecond
			}
			go func() {
				p.finishOutput(readDone, budget)
				close(returned)
			}()
			select {
			case <-d.begun:
			case <-time.After(2 * time.Second):
				t.Fatal("drain did not begin")
			}
			if how != "deadline" {
				select {
				case <-d.closed:
					t.Fatal("PTY closed before reader finished")
				default:
				}
				if how == "eof" {
					close(readDone)
				} else {
					p.stop()
				}
			}
			select {
			case <-returned:
			case <-time.After(2 * time.Second):
				t.Fatal("drain did not return")
			}
			select {
			case <-d.closed:
			default:
				t.Fatal("PTY not closed")
			}
		})
	}
}
