package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"roy-terminal/internal/term"
)

// Run only in the copied test executable spawned inside Roy's native PTY.
func TestNativePTYChild(t *testing.T) {
	if os.Getenv("ROY_TEST_PTY_CHILD") != "yes" {
		return
	}
	if os.Getenv("ROY_API_TOKEN") != "" || os.Getenv("ROY_PANE") != "1" ||
		!term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		t.Fatal("missing PTY or unexpected environment")
	}
	fmt.Println("roy-ready")
	input := bufio.NewScanner(os.Stdin)
	if !input.Scan() || input.Text() != "ping" {
		t.Fatal("bad input")
	}
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		x, y, err := term.GetSize(int(os.Stdout.Fd()))
		if err == nil && x == 88 && y == 24 {
			fmt.Println("roy-resized")
			if !input.Scan() || input.Text() != "finish" {
				t.Fatal("missing final input")
			}
			fmt.Println("roy-final-output")
			return
		}
	}
	t.Fatal("resize did not reach child")
}

// Windows CI uses real ConPTY even when the runner itself has no interactive
// desktop. This does not certify human keyboard/IME or provider compatibility.
func TestNativePTYRoundTrip(t *testing.T) {
	root := t.TempDir()
	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(root, "roy helper"+filepath.Ext(source))
	payload, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(prog, payload, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROY_TEST_PTY_CHILD", "yes")
	t.Setenv("ROY_API_TOKEN", "must-not-be-inherited")
	t.Setenv("ROY_SHELL_BIN", prog)
	p, err := openPane("P1", "shell", root, []string{"-test.run=^TestNativePTYChild$"}, 72, 18, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer p.stop()
	waitFor := func(marker string) {
		t.Helper()
		for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			var screen strings.Builder
			p.mu.Lock()
			for y := 0; y < p.emu.Height(); y++ {
				screen.WriteString(renderLine(p, y, p.emu.Width()))
			}
			p.mu.Unlock()
			if strings.Contains(screen.String(), marker) {
				return
			}
			if p.closed.Load() {
				break
			}
		}
		t.Fatalf("missing native terminal marker %s", marker)
	}
	waitFor("roy-ready")
	p.resize(88, 24)
	if err = p.send([]byte("ping\r")); err != nil {
		t.Fatal(err)
	}
	waitFor("roy-resized")
	if err = p.send([]byte("finish\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
		if p.cmd.ProcessState == nil || !p.cmd.ProcessState.Success() {
			t.Fatal("child failed")
		}
	case <-time.After(6 * time.Second):
		t.Fatal("child did not exit")
	}
	waitFor("roy-final-output")
}
