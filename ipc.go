package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

type endpoint struct {
	Port int
	Key  []byte
}
type request struct {
	Action, Provider, Cwd, NativeID string
	Args                            []string
	Width, Height                   int
	Data                            []byte
	Claude                          *claudeTarget `json:",omitempty"`
}
type answer struct {
	Error string
	Rows  []SessionRow
}
type daemon struct {
	ln       net.Listener
	key      []byte
	hub      *mux
	stopOnce sync.Once
}

func stateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, ".roy-terminal", "native")
	if err = os.MkdirAll(path, 0700); err != nil {
		return "", err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("unsafe state directory")
	}
	return path, checkOwner(st)
}
func sign(key []byte, role string, nonce []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("roy-terminal/3/" + role))
	h.Write(nonce)
	return h.Sum(nil)
}

// Mutually authenticate against a random, per-daemon secret before any
// terminal traffic. Neither a browser nor a stale port listener gets the key.
func handshake(c net.Conn, key []byte, server bool) error {
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	defer c.SetDeadline(time.Time{})
	var nonce [64]byte
	var got [32]byte
	if server {
		if _, e := io.ReadFull(c, nonce[:32]); e != nil {
			return e
		}
		if _, e := rand.Read(nonce[32:]); e != nil {
			return e
		}
		if _, e := c.Write(append(nonce[32:], sign(key, "server", nonce[:])...)); e != nil {
			return e
		}
		if _, e := io.ReadFull(c, got[:]); e != nil {
			return e
		}
		if !hmac.Equal(got[:], sign(key, "client", nonce[:])) {
			return errors.New("invalid client")
		}
	} else {
		if _, e := rand.Read(nonce[:32]); e != nil {
			return e
		}
		if _, e := c.Write(nonce[:32]); e != nil {
			return e
		}
		if _, e := io.ReadFull(c, nonce[32:]); e != nil {
			return e
		}
		if _, e := io.ReadFull(c, got[:]); e != nil {
			return e
		}
		if !hmac.Equal(got[:], sign(key, "server", nonce[:])) {
			return errors.New("invalid server")
		}
		if _, e := c.Write(sign(key, "client", nonce[:])); e != nil {
			return e
		}
	}
	return nil
}
func connect() (net.Conn, error) {
	path, err := stateDir()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(path, "endpoint.json"))
	if err != nil {
		return nil, err
	}
	var ep endpoint
	if json.Unmarshal(raw, &ep) != nil || len(ep.Key) != 32 || ep.Port < 1024 || ep.Port > 65535 {
		return nil, errors.New("invalid Roy endpoint")
	}
	c, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(ep.Port), 500*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if err = handshake(c, ep.Key, false); err != nil {
		c.Close()
		return nil, err
	}
	if err = negotiate(c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
func connectOrStart() (net.Conn, error) {
	if c, e := connect(); e == nil || errors.Is(e, errDaemonMismatch) {
		return c, e
	}
	exe, e := os.Executable()
	if e != nil {
		return nil, e
	}
	child := exec.Command(exe, "_daemon")
	platformDaemon(child)
	if e = child.Start(); e != nil {
		return nil, e
	}
	_ = child.Process.Release()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
		var c net.Conn
		if c, e = connect(); e == nil || errors.Is(e, errDaemonMismatch) {
			return c, e
		}
	}
	return nil, fmt.Errorf("local daemon unavailable (%v); run roy _daemon in another terminal for diagnostics", e)
}
func rpc(action string) ([]SessionRow, error) {
	c, e := connect()
	if e != nil {
		return nil, e
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if e = json.NewEncoder(c).Encode(request{Action: action}); e != nil {
		return nil, e
	}
	var resp answer
	if e = json.NewDecoder(io.LimitReader(c, 65536)).Decode(&resp); e != nil {
		return nil, e
	}
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	return resp.Rows, nil
}
func snapshot() ([]SessionRow, error) { return rpc("status") }

func runDaemon() error {
	path, e := stateDir()
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(path, "owner.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = lockFile(f); e != nil {
		return errors.New("another Roy daemon is running")
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer ln.Close()
	ep := endpoint{Port: ln.Addr().(*net.TCPAddr).Port, Key: make([]byte, 32)}
	if _, e = rand.Read(ep.Key); e != nil {
		return e
	}
	dest := filepath.Join(path, "endpoint.json")
	tmp, e := os.CreateTemp(path, "state-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	e = json.NewEncoder(tmp).Encode(ep)
	if err := tmp.Close(); err != nil {
		return err
	}
	if e != nil {
		return e
	}
	if e = os.Rename(tmp.Name(), dest); e != nil {
		return e
	}
	defer os.Remove(dest)
	srv := daemon{ln: ln, key: ep.Key, hub: &mux{dirty: make(chan struct{}, 1)}}
	slots := make(chan struct{}, 12)
	for {
		c, e := ln.Accept()
		if e != nil {
			if errors.Is(e, net.ErrClosed) {
				return nil
			}
			return e
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); srv.handle(c) }()
		default:
			c.Close()
		}
	}
}
func (s *daemon) shutdown() {
	s.stopOnce.Do(func() {
		m := s.hub
		m.mu.Lock()
		m.closing = true
		m.closePicker()
		var wg sync.WaitGroup
		for _, w := range m.spaces {
			for _, t := range w.tabs {
				for _, p := range t.root.panes() {
					wg.Add(1)
					go func() { defer wg.Done(); p.stop() }()
				}
			}
		}
		m.mu.Unlock()
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2200 * time.Millisecond):
		}
	})
}
func (s *daemon) handle(c net.Conn) {
	defer c.Close()
	if handshake(c, s.key, true) != nil {
		return
	}
	scanner := bufio.NewScanner(c)
	if !acceptClient(c, scanner) {
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	var req request
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &req) != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	m := s.hub
	switch req.Action {
	case "doctor":
		_ = c.SetWriteDeadline(time.Now().Add(3 * time.Second))
		_ = json.NewEncoder(c).Encode(inspectTools())
	case "status":
		m.mu.Lock()
		rows := m.rows()
		m.mu.Unlock()
		_ = json.NewEncoder(c).Encode(answer{Rows: rows})
	case "stop":
		s.shutdown()
		_ = json.NewEncoder(c).Encode(answer{})
		s.ln.Close()
	case "tui":
		m.mu.Lock()
		if m.attached || m.closing {
			m.mu.Unlock()
			_, _ = io.WriteString(c, "\x01Already attached. Detach the other client with Ctrl+B q.\r\n")
			return
		}
		// Reserve this attachment while probing without the mux lock.
		// Neither another client nor a pending Hub refresh may race it.
		var fresh hubSnapshot
		var target hubRow
		var checkErr error
		if req.Provider == "claude" && len(req.Args) != 0 {
			if m.probeBusy {
				m.mu.Unlock()
				_, _ = io.WriteString(c, "\x01Claude refresh in progress; retry shortly.\r\n")
				return
			}
			m.attached = true
			m.mu.Unlock()
			fresh, target, checkErr = checkClaudeRequest(req)
			m.mu.Lock()
			m.attached = false
			if m.closing {
				m.mu.Unlock()
				_, _ = io.WriteString(c, "\x01Daemon is stopping.\r\n")
				return
			}
		}
		m.resize(req.Width, req.Height)
		if req.Provider == "restore" || req.Provider == "focus" {
			var e error
			if req.Provider == "restore" {
				e = m.restore(req.Cwd)
			} else if len(req.Args) != 1 || !m.switchTo(req.Args[0]) {
				e = errors.New("unknown pane; check roy status")
			}
			if e != nil {
				empty := m.current() == nil
				m.mu.Unlock()
				_, _ = io.WriteString(c, "\x01"+safe(e.Error())+"\r\n")
				if empty {
					s.ln.Close()
				}
				return
			}
		} else if m.current() == nil || req.Provider != "" {
			provider := req.Provider
			if provider == "" {
				provider = "shell"
			}
			if provider != "shell" && provider != "claude" && provider != "codex" && provider != "ssh" {
				m.mu.Unlock()
				return
			}
			e := checkErr
			if e == nil {
				if fresh.loaded {
					e = m.openClaudeTarget(fresh, target)
				} else {
					e = m.launch('c', provider, req.Cwd, req.Args, req.NativeID)
				}
			}
			if e != nil {
				empty := m.current() == nil
				m.mu.Unlock()
				_, _ = io.WriteString(c, "\x01"+safe(e.Error())+"\r\n")
				if empty {
					s.ln.Close()
				}
				return
			}
		}
		m.attached = true
		m.paste = pasteState{}
		m.inputHalted = false
		m.prefix = false
		m.help = false
		m.note = ""
		m.screen = nil
		m.notify()
		m.mu.Unlock()
		defer func() {
			m.mu.Lock()
			m.closePicker()
			m.attached = false
			m.offset, m.frozen = 0, nil
			m.screen = nil
			empty := m.current() == nil
			m.mu.Unlock()
			if empty {
				s.ln.Close()
			}
		}()
		s.clientLoop(c, scanner)
	}
}
func (s *daemon) clientLoop(c net.Conn, scanner *bufio.Scanner) {
	m := s.hub
	inputs := make(chan request, 16)
	closed := make(chan struct{})
	defer close(closed)
	go func() {
		defer close(inputs)
		for scanner.Scan() {
			var r request
			if json.Unmarshal(scanner.Bytes(), &r) != nil {
				return
			}
			select {
			case inputs <- r:
			case <-closed:
				return
			}
		}
	}()
	var last time.Time
	var next <-chan time.Time
	priority := true
	for {
		select {
		case r, ok := <-inputs:
			if !ok {
				return
			}
			m.mu.Lock()
			exit := false
			switch r.Action {
			case "resize":
				m.resize(r.Width, r.Height)
			case "input":
				exit = m.input(r.Data)
			}
			m.mu.Unlock()
			if exit {
				return
			}
			priority = true
			continue
		case <-next:
			next = nil
		case <-m.dirty:
			// Render the first response to a key immediately. During continuous
			// output, coalesce frames; never block input waiting for a timer.
			if wait := time.Second/60 - time.Since(last); !priority && wait > 0 {
				if next == nil {
					next = time.After(wait)
				}
				continue
			}
		}
		m.mu.Lock()
		frame := m.render()
		m.mu.Unlock()
		if frame != "" {
			_ = c.SetWriteDeadline(time.Now().Add(4 * time.Second))
			if _, e := io.WriteString(c, frame); e != nil {
				return
			}
		}
		// Identical output also costs a render pass. Coalesce it just like a
		// sent frame, without delaying an incoming input or resize request.
		last = time.Now()
		priority = false
		next = nil
	}
}
