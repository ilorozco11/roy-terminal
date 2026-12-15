// Package tests runs only against an explicitly supplied, extracted preview.
// On Windows this checks real nested ConPTY + cmd, not desktop UI, IME or agents.
package tests

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"roy-terminal/internal/pty"
)

func TestPackagedShell(t *testing.T) {
	exe := os.Getenv("ROY_PACKAGED_EXE")
	if exe == "" {
		t.Skip("run scripts/package_preview.py to test the extracted binary")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("expected an absolute path to the packaged executable")
	}
	home := t.TempDir()
	shell, input := "/bin/sh", "echo $ROY_PROBE\r"
	nonce := rand.Text()
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "TERM=xterm-256color", "ROY_PROBE=" + nonce}
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		shell = filepath.Join(root, "System32", "cmd.exe")
		input = "echo %ROY_PROBE%\r"
		env = append(env, "SystemRoot="+root, "ComSpec="+shell, "TEMP="+home, "TMP="+home)
	}
	env = append(env, "ROY_SHELL_BIN="+shell)
	pt, err := pty.New()
	if err != nil {
		t.Fatal(err)
	}
	defer pt.Close()
	if err := pt.Resize(120, 32); err != nil {
		t.Fatal(err)
	}
	client := pt.Command(exe) // No arguments: same startup path as the user.
	client.Dir, client.Env = home, env
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	if unix, ok := pt.(pty.UnixPty); ok {
		_ = unix.Slave().Close()
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		stop := exec.CommandContext(ctx, exe, "stop")
		stop.Dir, stop.Env = home, env // Only ever stop this test's private daemon.
		if err := stop.Run(); err != nil {
			t.Errorf("test daemon cleanup: %v", err)
		}
	}()
	done := make(chan error, 1)
	go func() { done <- client.Wait() }()
	defer client.Process.Kill()

	// Drain asynchronously even during shutdown. Unlike typed letters, the
	// variable's expanded value proves the inner shell saw and ran our input.
	seen := make(chan string, 2)
	go func() {
		defer close(seen)
		buf, tail := make([]byte, 8192), ""
		for _, marker := range []string{"P1 shell", nonce} {
			for !strings.Contains(tail, marker) {
				n, err := pt.Read(buf)
				if n == 0 && err != nil {
					return
				}
				tail = tail[max(0, len(tail)-len(marker)):] + string(buf[:n])
			}
			seen <- marker
		}
		_, _ = io.Copy(io.Discard, pt)
	}()
	waitFor := func(marker string) {
		t.Helper()
		select {
		case got := <-seen:
			if got != marker {
				t.Fatal("missing packaged TUI or shell output")
			}
		case <-time.After(15 * time.Second):
			t.Fatal("timed out waiting for packaged TUI or shell output")
		}
	}
	waitFor("P1 shell")
	if _, err := io.WriteString(pt, input); err != nil {
		t.Fatal(err)
	}
	waitFor(nonce)
	if _, err := io.WriteString(pt, "\x02q"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("Ctrl+B q did not detach the client")
	}
	checkDetachedAPI(t, exe, home, env)
}

func checkDetachedAPI(t *testing.T, exe, home string, env []string) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	_ = ln.Close()
	_, port, _ := net.SplitHostPort(addr.String())
	key := rand.Text() + rand.Text()
	server := exec.Command(exe, "serve", port)
	server.Dir, server.Env = home, append(env, "ROY_API_TOKEN="+key)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Process.Kill(); _ = server.Wait() }()
	c := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "http://"+addr.String()+"/api/v1/sessions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); time.Sleep(60 * time.Millisecond) {
		res, err := c.Do(req)
		if err != nil {
			continue
		}
		defer res.Body.Close()
		var data struct {
			Version, Total int
			Source         string
			Sessions       []struct {
				ID, Provider, Status string
				Active               bool
			}
		}
		if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&data) != nil ||
			data.Version != 1 || data.Source != "roy" || data.Total != 1 || len(data.Sessions) != 1 {
			t.Fatalf("expected one live pane after detach, HTTP %d", res.StatusCode)
		}
		s := data.Sessions[0]
		if s.ID != "P1" || s.Provider != "shell" || !s.Active || (s.Status != "running" && s.Status != "output") {
			t.Fatal("missing live shell after detach")
		}
		return
	}
	t.Fatal("packaged API did not start")
}
