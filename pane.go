package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pty "roy-terminal/internal/pty"
	vt "roy-terminal/internal/vt"
)

func localExe(path string) bool {
	if !filepath.IsAbs(path) || runtime.GOOS == "windows" && (strings.HasPrefix(path, "\\") || strings.HasPrefix(path, "/") || !strings.EqualFold(filepath.Ext(path), ".exe")) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
		return false
	}
	self, _ := os.Executable()
	app, err := os.Stat(self)
	return err == nil && !os.SameFile(app, info)
}

// Resolve to an actual local executable. Never invoke cmd /c, a .cmd shim, or WSL.
func program(tool string) (string, error) {
	if value := os.Getenv("ROY_" + strings.ToUpper(tool) + "_BIN"); value != "" {
		if !localExe(value) {
			return "", fmt.Errorf("invalid ROY_%s_BIN", strings.ToUpper(tool))
		}
		return value, nil
	}
	names := []string{tool}
	if tool == "shell" {
		if runtime.GOOS != "windows" {
			if p := os.Getenv("SHELL"); localExe(p) {
				return p, nil
			}
			return "/bin/sh", nil
		}
		names = []string{"pwsh", "powershell", "cmd"}
	}
	for _, n := range names {
		if runtime.GOOS == "windows" {
			n += ".exe"
		}
		if p, e := exec.LookPath(n); e == nil && localExe(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("missing native %s executable; run roy doctor", tool)
}

// On Windows an npm-installed agent can be a .cmd file. Resolve only the two
// known JS entry points and launch an explicitly trusted external node.exe.
// No command interpreter or implicit working-directory lookup is used.
func commandSpec(tool string, args []string) (string, []string, error) {
	exe, err := program(tool)
	if err == nil || runtime.GOOS != "windows" || os.Getenv("ROY_"+strings.ToUpper(tool)+"_BIN") != "" ||
		(tool != "claude" && tool != "codex") {
		return exe, args, err
	}
	node := os.Getenv("ROY_NODE_BIN")
	if !localExe(node) || !strings.EqualFold(filepath.Base(node), "node.exe") {
		return "", nil, err
	}
	entry := "@anthropic-ai/claude-code/cli.js"
	if tool == "codex" {
		entry = "@openai/codex/bin/codex.js"
	}
	for _, base := range filepath.SplitList(os.Getenv("PATH")) {
		if !validPath(base) {
			continue
		}
		filename := filepath.Join(base, "node_modules", entry)
		if info, e := os.Stat(filename); e == nil && info.Mode().IsRegular() {
			return node, append([]string{filename}, args...), nil
		}
	}
	return "", nil, err
}
func paneEnvironment() []string {
	var result []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "ROY_API_TOKEN", "TERM", "COLORTERM", "COLUMNS", "LINES", "PWD", "ROY_PANE":
			continue
		}
		result = append(result, entry)
	}
	return append(result, "TERM=xterm-256color", "COLORTERM=truecolor", "ROY_PANE=1")
}

type pane struct {
	id, provider, cwd string
	// Session references are private daemon state only, never exported by rows().
	nativeID, shortID string
	backgroundPID     int // PID of attached Claude job, not the local attach client
	pt                pty.Pty
	cmd               *pty.Cmd
	emu               *vt.Emulator
	mu                sync.Mutex // protects the emulator, including scrollback, never a network write
	done              chan struct{}
	input             chan []byte
	resizePending     bool // mux lock; last requested PTY size was rejected
	writeFailed       chan struct{}
	stopOnce          sync.Once
	closed            atomic.Bool
	version           atomic.Uint64
	hideOutput        atomic.Bool // published by the renderer before sampling visible versions
	lastOutput        atomic.Int64
	notify            func()
}

func openPane(id, provider, cwd string, args []string, w, h int, notify func()) (*pane, error) {
	exe, args, err := commandSpec(provider, args)
	if err != nil {
		return nil, err
	}
	if info, e := os.Stat(cwd); e != nil || !info.IsDir() {
		return nil, errors.New("project directory not available")
	}
	pt, err := pty.New()
	if err != nil {
		return nil, err
	}
	if err = pt.Resize(w, h); err != nil {
		pt.Close()
		return nil, err
	}
	cmd := pt.Command(exe, args...)
	cmd.Dir = cwd
	cmd.Env = append(paneEnvironment(), "PWD="+cwd)
	if err = cmd.Start(); err != nil {
		pt.Close()
		return nil, err
	}
	if unix, ok := pt.(pty.UnixPty); ok {
		_ = unix.Slave().Close()
	}
	p := &pane{id: id, provider: provider, cwd: cwd, pt: pt, cmd: cmd, emu: vt.NewEmulator(w, h), notify: notify, done: make(chan struct{}), input: make(chan []byte, 64), writeFailed: make(chan struct{})}
	p.emu.SetScrollbackSize(300)
	p.version.Store(1)
	outputDone := make(chan struct{})
	go func() {
		p.readOutput()
		close(outputDone)
	}()
	go p.writeInput()
	go p.drainReplies()
	go func() {
		_ = p.cmd.Wait()
		p.closed.Store(true)
		p.version.Add(1)
		p.notify()
		p.finishOutput(outputDone, time.Second)
	}()
	return p, nil
}

// finishOutput runs only on natural process exit. An EOF from the reader
// means even the last PTY chunk has reached the emulator. Bound the grace
// period in case another process keeps a console or slave descriptor open;
// explicit stop must still be able to cancel this wait immediately.
func (p *pane) finishOutput(outputDone <-chan struct{}, budget time.Duration) {
	if d, ok := p.pt.(interface{ BeginOutputDrain() }); ok {
		d.BeginOutputDrain()
	}
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case <-outputDone:
	case <-timer.C:
	case <-p.done:
		return
	}
	p.stop()
}

func (p *pane) stop() {
	p.stopOnce.Do(func() {
		close(p.done)
		if !p.closed.Load() {
			_ = p.cmd.Process.Kill()
		}
		p.closed.Store(true)
		_ = p.pt.Close()
		_ = p.emu.Close()
	})
}
func (p *pane) readOutput() {
	buf := make([]byte, 32*1024)
	for {
		n, err := p.pt.Read(buf)
		if n > 0 {
			p.mu.Lock()
			_, _ = p.emu.Write(buf[:n])
			p.mu.Unlock()
			p.outputReady()
		}
		if err != nil {
			return
		}
	}
}

// A pane always drains its PTY and publishes its latest status. Only suppress
// repaint requests from panes not visible in the current frame. Completion
// and error notifications are independent of this optimization.
func (p *pane) outputReady() {
	p.lastOutput.Store(time.Now().UnixMilli())
	p.version.Add(1)
	if !p.hideOutput.Load() {
		p.notify()
	}
}

func (p *pane) writeInput() {
	for {
		select {
		case <-p.done:
			return
		case b := <-p.input:
			for len(b) > 0 {
				n, err := p.pt.Write(b)
				if err != nil || n <= 0 {
					close(p.writeFailed)
					p.version.Add(1)
					p.notify()
					return
				}
				b = b[n:]
			}
		}
	}
}
func (p *pane) send(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	if p.closed.Load() {
		return errors.New("pane has exited; Ctrl+B x closes it")
	}
	select {
	case <-p.writeFailed:
		return io.ErrClosedPipe
	default:
	}
	select {
	case p.input <- append([]byte(nil), b...):
		return nil
	case <-p.done:
		return io.ErrClosedPipe
	default:
		return errInputBusy
	}
}

// The emulator answers DEC/DA and cursor queries. A client never interprets
// untrusted OSC, clipboard or title sequences emitted by a subprocess.
func (p *pane) drainReplies() {
	b := make([]byte, 4096)
	for {
		n, err := p.emu.Read(b)
		if n > 0 {
			_ = p.send(b[:n])
		}
		if err != nil {
			return
		}
	}
}
func (p *pane) status() string {
	if p.closed.Load() {
		return "exited"
	}
	if time.Now().UnixMilli()-p.lastOutput.Load() < 1200 {
		return "output"
	}
	return "running"
}
