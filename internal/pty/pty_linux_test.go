package pty

import (
	"errors"
	"os"
	"testing"
	"time"

	"roy-terminal/internal/term"
)

func TestMasterCloseInterruptsPendingIO(t *testing.T) {
	pt, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer pt.Close()
	slave := pt.(UnixPty).Slave()
	fd := int(slave.Fd())
	if _, err = term.MakeRaw(fd); err != nil {
		t.Fatal(err)
	}
	// Hold a duplicate of the slave open, so closing Roy's copy alone cannot
	// produce EOF. A blocking master would wedge its own Close indefinitely.
	other, err := os.OpenFile(slave.Name(), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	done := make(chan error, 3)
	go func() { _, e := pt.Read(make([]byte, 1)); done <- e }()
	go func() { _, e := pt.Write(make([]byte, 1<<20)); done <- e }()
	time.Sleep(15 * time.Millisecond)
	go func() { done <- pt.Close() }()
	deadline := time.After(3 * time.Second)
	for i := 0; i < 3; i++ {
		select {
		case e := <-done:
			if e != nil && !errors.Is(e, os.ErrClosed) {
				t.Fatal(e)
			}
		case <-deadline:
			t.Fatal("blocked master read/write or close")
		}
	}
}
