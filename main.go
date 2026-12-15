package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"roy-terminal/internal/term"
)

const version = "0.4.0"
const usage = "Roy Terminal " + version + `
  roy tui [NAME]         Start a native session or reattach
  roy add NAME DIR       Register a trusted project; roy projects lists it
  roy list [QUERY]       Claude live snapshot + filename-only history
  roy bind UUID NAME     Bind Claude history to a saved project
  roy attach SHORT_ID    Attach a running Claude background process
  roy resume UUID        Reopen an eligible Claude conversation
  roy codex-resume UUID NAME   Reopen a Codex session in a trusted project
  roy shell|claude|codex Start a fresh managed tab
  roy ssh USER@HOST      Open native OpenSSH in a managed tab
  roy restore            Rebuild a saved layout using NEW shells in this directory
  roy focus P1           Reattach directly to a managed pane
  roy status             Show managed pane metadata, no transcript
  roy serve [PORT]       Loopback read-only dashboard / API
  roy stop               Close all managed panes and stop the daemon
  roy doctor             Check native tool discovery

Ctrl+B then g for Session Hub, ? for help, q to detach. Separate Herdr and WSL not required.
`

func main() {
	if e := runRoy(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "Roy:", safe(e.Error()))
		os.Exit(1)
	}
}
func runRoy(args []string) error {
	if len(args) == 0 {
		args = []string{"tui"}
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("Roy Terminal", version)
		return nil
	case "help", "--help", "-h":
		fmt.Print(usage)
		return nil
	case "add", "projects", "list", "bind", "attach", "resume", "codex-resume":
		return projectCommands(args)
	case "_daemon":
		return runDaemon()
	case "serve":
		return serveAPI(args[1:], snapshot)
	case "doctor":
		fmt.Printf("Roy Terminal %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		for _, t := range []string{"shell", "claude", "codex", "ssh"} {
			_, _, e := commandSpec(t, nil)
			state := "available"
			if e != nil {
				state = "not detected"
			}
			fmt.Println(t+":", state)
		}
		return nil
	case "status":
		rows, e := snapshot()
		if e != nil {
			return errors.New("no reachable session; use roy tui")
		}
		return json.NewEncoder(os.Stdout).Encode(rows)
	case "stop":
		if len(args) != 1 {
			return errors.New("use roy stop")
		}
		_, e := rpc("stop")
		if os.IsNotExist(e) {
			return nil
		}
		return e
	case "tui", "restore", "focus", "shell", "claude", "codex", "ssh":
		if os.Getenv("ROY_PANE") != "" {
			return errors.New("already inside a pane; use Ctrl+B c")
		}
		if args[0] == "focus" {
			if len(args) != 2 {
				return errors.New("use roy focus P1")
			}
		} else if args[0] == "ssh" {
			if len(args) != 2 || args[1] == "" || strings.HasPrefix(args[1], "-") || strings.ContainsAny(args[1], " \t\r\n") {
				return errors.New("use roy ssh USER@HOST")
			}
		} else if len(args) > 2 || (args[0] == "restore" && len(args) != 1) {
			return errors.New("unexpected arguments")
		}
		cwd, e := os.Getwd()
		if e != nil {
			return e
		}
		if len(args) == 2 && args[0] != "ssh" && args[0] != "focus" {
			projects, e := loadProjects()
			if e != nil {
				return e
			}
			cwd, e = projects.lookup(args[1])
			if e != nil {
				return e
			}
			args = args[:1]
		}
		tool := args[0]
		if tool == "tui" {
			tool = ""
		}
		return attachClient(request{Action: "tui", Provider: tool, Args: args[1:], Cwd: cwd})
	default:
		return errors.New("unknown command; use roy help")
	}
}
func attachClient(req request) error {
	if os.Getenv("ROY_PANE") != "" {
		return errors.New("already inside a pane; use Ctrl+B c")
	}
	fd := int(os.Stdin.Fd())
	out := int(os.Stdout.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(out) {
		return errors.New("use an interactive terminal")
	}
	w, h, e := term.GetSize(out)
	if e != nil {
		return e
	}
	req.Width = w
	req.Height = h
	c, e := connectOrStart()
	if e != nil {
		return e
	}
	defer c.Close()
	orig, e := term.MakeRaw(fd)
	if e != nil {
		return e
	}
	defer term.Restore(fd, orig)
	restore, e := consoleMode()
	if e != nil {
		return e
	}
	defer restore()
	enc := json.NewEncoder(c)
	var encMu sync.Mutex
	send := func(r request) error {
		encMu.Lock()
		defer encMu.Unlock()
		return enc.Encode(r)
	}
	if e = send(req); e != nil {
		return e
	}
	buf := make([]byte, 64*1024)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, e := c.Read(buf)
	if n > 0 && buf[0] == 1 {
		return errors.New(strings.TrimSpace(string(buf[1:n])))
	}
	if e != nil {
		return e
	}
	_ = c.SetReadDeadline(time.Time{})
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer fmt.Print("\x1b[0m\x1b[?7h\x1b[?25h\x1b[?1049l")
	if _, e = os.Stdout.Write(buf[:n]); e != nil {
		return e
	}
	done := make(chan error, 2)
	go func() {
		for {
			n, err := c.Read(buf)
			if n > 0 {
				if _, err := os.Stdout.Write(buf[:n]); err != nil {
					done <- err
					return
				}
			}
			if err != nil {
				done <- nil
				return
			}
		}
	}()
	go func() {
		input := make([]byte, 8192)
		for {
			n, err := os.Stdin.Read(input)
			if n > 0 {
				if e := send(request{Action: "input", Data: input[:n]}); e != nil {
					done <- e
					return
				}
			}
			if err != nil {
				done <- nil
				return
			}
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-sig:
			return nil
		case e := <-done:
			return e
		case <-tick.C:
			x, y, err := term.GetSize(out)
			if err == nil && (w != x || h != y) {
				w = x
				h = y
				if err = send(request{Action: "resize", Width: w, Height: h}); err != nil {
					return err
				}
			}
		}
	}
}
