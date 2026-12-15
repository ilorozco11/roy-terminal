package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"roy-terminal/internal/term"
)

// SessionRow is intentionally narrower than a daemon pane. Never expose paths,
// command lines, terminal bytes, provider session IDs or IPC credentials here.
type SessionRow struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Status    string `json:"status"`
	Workspace string `json:"workspace"`
	Tab       string `json:"tab"`
	Active    bool   `json:"active"`
}

var apiOpaqueID = regexp.MustCompile(`^[PWT][0-9]{1,20}$`)
var apiTokenFormat = regexp.MustCompile(`^[a-zA-Z0-9_-]{32,256}$`)

func (row SessionRow) public() bool {
	if !apiOpaqueID.MatchString(row.ID) || row.ID[0] != 'P' ||
		!apiOpaqueID.MatchString(row.Workspace) || row.Workspace[0] != 'W' ||
		!apiOpaqueID.MatchString(row.Tab) || row.Tab[0] != 'T' {
		return false
	}
	switch row.Provider {
	case "shell", "claude", "codex", "ssh":
	default:
		return false
	}
	switch row.Status {
	case "running", "output", "exited":
		return true
	}
	return false
}

func apiAddress(args []string) (string, error) {
	port := 47832
	if len(args) > 0 {
		n, err := strconv.ParseUint(args[0], 10, 16)
		if len(args) != 1 || err != nil || n < 1024 {
			return "", errors.New("usage: roy serve [port] (1024..65535)")
		}
		port = int(n)
	}
	return "127.0.0.1:" + strconv.Itoa(port), nil
}

func serveAPI(args []string, snapshot func() ([]SessionRow, error)) error {
	host, err := apiAddress(args)
	if err != nil {
		return err
	}
	token, supplied := os.LookupEnv("ROY_API_TOKEN")
	if !supplied && term.IsTerminal(int(os.Stderr.Fd())) {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		token = base64.RawURLEncoding.EncodeToString(b[:])
	}
	if !apiTokenFormat.MatchString(token) {
		return errors.New("set ROY_API_TOKEN to 32–256 random base64url characters or start roy serve interactively without the variable")
	}
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           apiHandler(host, token, snapshot),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 8 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192,
	}
	fmt.Fprintf(os.Stderr, "Roy Terminal · http://%s/ · read-only · Ctrl+C to stop\n", host)
	if !supplied {
		fmt.Fprintln(os.Stderr, "Temporary dashboard token:", token)
	}
	return server.Serve(listener)
}

func apiHandler(host, token string, snapshot func() ([]SessionRow, error)) http.Handler {
	// Coalesce browser tabs; a failed refresh never serves stale panes as live.
	var mu sync.Mutex
	var cached []byte
	var until time.Time
	read := func() []byte {
		mu.Lock()
		defer mu.Unlock()
		if time.Now().Before(until) {
			return cached
		}
		rows, err := snapshot()
		until, cached = time.Now().Add(time.Second), nil
		if err != nil {
			return nil
		}
		if rows == nil {
			rows = []SessionRow{}
		}
		for _, row := range rows {
			if !row.public() {
				return nil
			}
		}
		cached, _ = json.Marshal(struct {
			Version     int          `json:"version"`
			Source      string       `json:"source"`
			GeneratedAt time.Time    `json:"generatedAt"`
			Total       int          `json:"total"`
			Sessions    []SessionRow `json:"sessions"`
		}{1, "roy", time.Now().UTC(), len(rows), rows})
		return cached
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; style-src 'self'; script-src 'self'")
		fail := func(status int, reason string) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": reason})
		}
		origin, site := r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site")
		if r.Host != host || len(r.Header.Values("Origin")) > 1 || (origin != "" && origin != "http://"+host) ||
			len(r.Header.Values("Sec-Fetch-Site")) > 1 || (site != "" && site != "same-origin" && site != "none") {
			fail(403, "forbidden")
			return
		}
		if r.Method != http.MethodGet || r.ContentLength != 0 {
			h.Set("Allow", http.MethodGet)
			fail(405, "get_only")
			return
		}
		switch r.RequestURI {
		case "/", "/board.css", "/board.js":
			boardAsset(w, r.RequestURI)
			return
		case "/health", "/api/v1/sessions":
		default:
			fail(404, "not_found")
			return
		}
		if !apiTokenFormat.MatchString(token) || len(r.Header.Values("Authorization")) != 1 ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			h.Set("WWW-Authenticate", "Bearer")
			fail(401, "unauthorized")
			return
		}
		if r.RequestURI == "/health" {
			_, _ = w.Write([]byte(`{"ok":true,"version":1}`))
			return
		}
		payload := read()
		if payload == nil {
			fail(503, "unavailable")
			return
		}
		_, _ = w.Write(payload)
	})
}
