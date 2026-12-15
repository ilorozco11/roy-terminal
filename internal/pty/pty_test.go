package pty

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	"roy-terminal/internal/term"
)

func argvFixture() []string {
	return []string{"", "tiếng Việt", "path with spaces\\", "a\tb", "a\\\"b", "& | ; % ^ $ ( )", "x=y"}
}

func TestNativeChild(t *testing.T) {
	if os.Getenv("ROY_INTERNAL_PTY_CHILD") != "argv" {
		return
	}
	if len(os.Args) < 3 || os.Args[2] != "--" || !reflect.DeepEqual(os.Args[3:], argvFixture()) {
		os.Exit(11)
	}
	if os.Getenv("ROY_TEST_UTF8") != "Cà phê ☕" {
		os.Exit(12)
	}
	cwd, err := os.Stat(".")
	if err != nil {
		os.Exit(13)
	}
	expected, err := os.Stat(os.Getenv("ROY_TEST_CWD"))
	if err != nil || !os.SameFile(cwd, expected) {
		os.Exit(14)
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdout.Fd())) {
		os.Exit(15)
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		os.Exit(16)
	}
	if term.Restore(fd, old) != nil {
		os.Exit(17)
	}
	// Distinct non-zero status also exercises error propagation through Wait.
	os.Exit(19)
}

func TestNativeArgvExitAndEnvironment(t *testing.T) {
	app, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pt, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer pt.Close()
	for _, dims := range [][2]int{{0, 1}, {-1, 1}, {1, 0}, {1, 32768}, {32768, 1}} {
		if pt.Resize(dims[0], dims[1]) == nil {
			t.Fatalf("accepted invalid size %v", dims)
		}
	}
	if err = pt.Resize(91, 22); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-test.run=^TestNativeChild$", "--"}, argvFixture()...)
	c := pt.Command(app, args...)
	c.Dir = t.TempDir()
	c.Env = append(os.Environ(), "ROY_INTERNAL_PTY_CHILD=argv", "ROY_TEST_UTF8=Cà phê ☕", "ROY_TEST_CWD="+c.Dir)
	if err = c.Start(); err != nil {
		t.Fatal(err)
	}
	if p, ok := pt.(UnixPty); ok {
		_ = p.Slave().Close()
	}
	drain := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, pt); close(drain) }()
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	select {
	case err = <-exited:
		var status *exec.ExitError
		if !errors.As(err, &status) || status.ExitCode() != 19 {
			t.Fatalf("child check failed: %v", err)
		}
	case <-time.After(12 * time.Second):
		_ = c.Process.Kill()
		t.Fatal("child hung")
	}
	if err = pt.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-drain:
	case <-time.After(5 * time.Second):
		t.Fatal("read still blocked after Close")
	}
	if err = pt.Resize(80, 24); err == nil {
		t.Fatal("resize after close")
	}
}

func TestNativeStartRejectsNUL(t *testing.T) {
	app, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pt, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer pt.Close()
	c := pt.Command(app, "-test.run=^$", "--", "one\x00two")
	if err = c.Start(); err == nil {
		_ = c.Process.Kill()
		_ = c.Wait()
		t.Fatal("embedded NUL accepted")
	}
}
