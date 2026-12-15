package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testHubID = "1d3a56ab-1278-4111-acde-75bfebcc0000"

func TestHubPrivateIdentityAndDedup(t *testing.T) {
	m, a, b := regressionMux(t)
	a.provider, a.nativeID, a.shortID = "claude", testHubID, "bg-demo"
	b.provider, b.nativeID = "codex", testHubID
	for _, tc := range []struct {
		tool   string
		args   []string
		expect *pane
	}{
		{"claude", []string{"--resume", strings.ToUpper(testHubID)}, a},
		{"claude", []string{"attach", "bg-demo"}, a},
	} {
		if err := m.add('c', tc.tool, a.cwd, tc.args); err != nil || m.current().focus != tc.expect || len(m.rows()) != 2 {
			t.Fatal("did not return to matching pane", tc.args, err)
		}
	}
	if err := m.add('c', "claude", "different", []string{"attach", "bg-demo"}); err == nil {
		t.Fatal("accepted a conflicting project")
	}
	if err := m.launch('c', "claude", a.cwd, []string{"attach", "bg-demo"}, "2"+testHubID[1:]); err == nil {
		t.Fatal("recycled handle overwrote managed identity")
	}
	data, _ := json.Marshal([]any{m.rows(), m.layoutFile()})
	for _, secret := range []string{a.nativeID, a.shortID, a.cwd} {
		if strings.Contains(string(data), secret) {
			t.Fatal("private data in dashboard or layout")
		}
	}
	a.closed.Store(true)
	if p, _ := m.owner(a.provider, a.nativeID, a.shortID); p != nil {
		t.Fatal("exited pane still owns conversation")
	}
}

func TestCodexResumeDoesNotReuseLaunchIdentity(t *testing.T) {
	m, a, b := regressionMux(t)
	a.provider, a.nativeID = "codex", testHubID // simulated stale launch metadata
	other := "22222222-3456-7890-1234-567890123456"
	for _, sid := range []string{strings.ToUpper(testHubID), other} {
		args := []string{"resume", sid}
		id, short, argv, err := launchIdentity("codex", args, "")
		if err != nil || id != "" || short != "" || len(argv) != 2 || argv[1] != sid {
			t.Fatalf("Codex UUID should be argv only: %v %v %v %v", id, short, argv, err)
		}
		if p, _ := m.owner("codex", sid, ""); p != nil {
			t.Fatal("claimed ownership of an unverified Codex thread")
		}
		for _, dir := range []string{a.cwd, "another-project"} {
			err := m.add('c', "codex", dir, args)
			if err == nil || !strings.Contains(err.Error(), "roy focus") || m.current().focus != b || len(m.rows()) != 2 {
				t.Fatalf("unverified Codex resume changed focus or started a duplicate: %v", err)
			}
		}
	}
	if _, _, _, err := launchIdentity("codex", []string{"resume", "not-an-id"}, ""); err == nil {
		t.Fatal("invalid Codex UUID accepted")
	}
	a.nativeID = "" // a fresh pane also has no trustworthy current identity
	if !m.hasLiveCodex() || !m.switchTo(a.id) || m.current().focus != a {
		t.Fatal("missing live Codex guard or explicit pane focus")
	}
	a.closed.Store(true)
	if m.hasLiveCodex() {
		t.Fatal("exited Codex still blocks resume")
	}
}

func TestHubMetadataAllowlist(t *testing.T) {
	cwd := isolatedRoy(t)
	pid := 59
	r := agentMeta{Kind: "background", Cwd: cwd, ID: "support", State: "blocked", Status: "idle", Pid: &pid, SessionID: testHubID}
	rows, ok := makeSessions([]agentMeta{r}, true, nil, projectFile{})
	if !ok || rows[0].status != "blocked" || rows[0].action != "attach" {
		t.Fatal("idle masked blocked")
	}
	r.Status = "waiting"
	r.WaitingFor = "permission prompt"
	if rows, _ := makeSessions([]agentMeta{r}, true, nil, projectFile{}); rows[0].reason != r.WaitingFor {
		t.Fatal("valid reason lost")
	}
	r.WaitingFor = "private text"
	if rows, _ := makeSessions([]agentMeta{r}, true, nil, projectFile{}); rows[0].reason != "" {
		t.Fatal("unrecognized reason exported")
	}
	r.Kind, r.State = "interactive", "untrusted state"
	if rows, ok := makeSessions([]agentMeta{r}, true, nil, projectFile{}); ok || len(rows) != 0 {
		t.Fatal("untrusted interactive state accepted")
	}
}

func TestHubStableSelectionAndFocus(t *testing.T) {
	m, a, b := regressionMux(t)
	// No provider is ever called: install a finished synthetic snapshot.
	m.picker = &picker{snap: hubSnapshot{loaded: true, available: true, complete: true}}
	m.buildPicker()
	m.input([]byte{'k'})
	r, ok := m.picker.selection()
	if !ok || r.pane != a.id {
		t.Fatal("did not select sibling")
	}
	m.picker.snap.sessions = []sessionLine{{provider: "interactive", status: "waiting", sid: testHubID}}
	m.buildPicker()
	r, _ = m.picker.selection()
	if r.pane != a.id {
		t.Fatal("selection jumped during refresh")
	}
	m.input([]byte("b"))
	if len(m.picker.rows) != 1 || m.picker.rows[0].sid != testHubID {
		t.Fatal("waiting session missing from blocked filter")
	}
	m.input([]byte("a/P1\rleaked"))
	if m.picker != nil || m.current().focus != a || len(a.input)+len(b.input) != 0 {
		t.Fatal("picker input leaked into pane")
	}
	m.picker = &picker{}
	m.input([]byte{2})
	if !m.input([]byte{'q'}) || len(a.input) != 0 {
		t.Fatal("split prefix routed q to child")
	}
}

func TestHubHistoryBudget(t *testing.T) {
	home := isolatedRoy(t)
	root := filepath.Join(home, ".claude", "projects", "synthetic")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		name := fmt.Sprintf("%s%04d.jsonl", testHubID[:32], i)
		if err := os.WriteFile(filepath.Join(root, name), []byte("never read"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if result, ok := historyIndex(ctx, 4); ok || len(result) > 3 {
		t.Fatal("history budget ignored")
	}
	cancel()
	if result, ok := historyIndex(ctx, 400); ok || len(result) != 0 {
		t.Fatal("cancelled history returned data")
	}
	if result, ok := historyIDs(); !ok || len(result) != 8 {
		t.Fatal("explicit list should still find all history")
	}
}

func TestHubBrandNewIdentity(t *testing.T) {
	id, short, args, err := launchIdentity("claude", nil, "")
	id2, _, _, _ := launchIdentity("claude", nil, "")
	if err != nil || short != "" || !validUUID.MatchString(id) || id[14] != '4' || id2 == id || strings.Join(args, " ") != "--session-id "+id {
		t.Fatal("missing unique launch identity")
	}
	if _, _, _, err := launchIdentity("claude", []string{"attach", "--unsafe"}, ""); err == nil {
		t.Fatal("unsafe handle")
	}
}

func TestHubLabelSanitization(t *testing.T) {
	out := bar("Dự án \x1b]52;fake\a\u202e", 28, "")
	if !strings.Contains(out, "Dự án") || strings.ContainsAny(strings.TrimSuffix(out, "\x1b[0m"), "\x1b\a\u202e") {
		t.Fatalf("unsafe label: %q", out)
	}
}
