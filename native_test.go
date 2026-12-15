package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	vt "github.com/charmbracelet/x/vt"
)

func isolatedRoy(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	return home
}

func TestIPCAuthentication(t *testing.T) {
	for _, wrong := range []bool{false, true} {
		left, right := net.Pipe()
		good := bytes.Repeat([]byte("a"), 32)
		key := append([]byte(nil), good...)
		if wrong {
			key[4]++
		}
		done := make(chan error, 1)
		go func() { defer left.Close(); done <- handshake(left, good, true) }()
		e := handshake(right, key, false)
		right.Close()
		serverErr := <-done
		if (e != nil) != wrong || (serverErr != nil) != wrong {
			t.Fatal("client/server authentication mismatch", e, serverErr)
		}
	}
}
func TestLayoutAndDirectionalFocus(t *testing.T) {
	p, q, r := &pane{id: "P1", cwd: "PRIVATE"}, &pane{id: "P2"}, &pane{id: "P3"}
	tab1 := &tab{id: "T1", root: &node{a: &node{a: &node{p: p}, b: &node{p: q}, ratio: 50}, b: &node{p: r}, side: true, ratio: 50}, focus: p}
	m := mux{width: 122, height: 34, spaces: []*space{{id: "W1", tabs: []*tab{tab1}}}}
	if len(m.tiles()) != 3 {
		t.Fatal("missing split")
	}
	m.move('j')
	if tab1.focus != q {
		t.Fatal("down")
	}
	m.move('l')
	if tab1.focus != r {
		t.Fatal("right")
	}
	f := m.layoutFile()
	if !f.valid() {
		t.Fatal("invalid snapshot")
	}
	raw, _ := json.Marshal(f)
	if bytes.Contains(raw, []byte("PRIVATE")) {
		t.Fatal("saved private directory")
	}
	w := &f.Spaces[0]
	w.Tabs[0].Root.Ratio = 99
	if f.valid() {
		t.Fatal("accepted corrupt geometry")
	}
	tab1.root = tab1.root.remove(r)
	if len(tab1.root.panes()) != 2 {
		t.Fatal("orphaned split")
	}
}
func TestPaneMetadataNoSecrets(t *testing.T) {
	t.Setenv("ROY_API_TOKEN", "private-marker")
	if strings.Contains(strings.Join(paneEnvironment(), "\n"), "private-marker") {
		t.Fatal("inherited API token")
	}
	p := &pane{id: "P1", cwd: "private/dir", provider: "shell"}
	m := mux{spaces: []*space{{id: "W1", tabs: []*tab{{id: "T1", root: &node{p: p}, focus: p}}}}}
	raw, _ := json.Marshal(m.rows())
	if bytes.Contains(raw, []byte("private")) || !bytes.Contains(raw, []byte("P1")) {
		t.Fatal("metadata mismatch")
	}
}
func TestHistoryAndProjectBinding(t *testing.T) {
	home := isolatedRoy(t)
	dir := filepath.Join(home, "Dự án & (1)")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := projectCommands([]string{"add", "demo", dir}); err != nil {
		t.Fatal(err)
	}
	if err := projectCommands([]string{"add", "demo", dir}); err == nil {
		t.Fatal("duplicate alias")
	}
	if err := projectCommands([]string{"add", "bad;rm", dir}); err == nil {
		t.Fatal("unsafe alias")
	}
	id := "acbd0000-1234-1111-2222-000011112222"
	folder := filepath.Join(home, ".claude", "projects", "unused")
	if e := os.MkdirAll(folder, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte("not parsed"), 0600); e != nil {
		t.Fatal(e)
	}
	if err := projectCommands([]string{"bind", id, "demo"}); err != nil {
		t.Fatal(err)
	}
	d, err := loadProjects()
	if err != nil {
		t.Fatal(err)
	}
	cwd, e := d.lookup("demo")
	if e != nil || d.Links[id] != cwd {
		t.Fatal("binding lost", e)
	}
}
func TestLiveEligibility(t *testing.T) {
	cwd := isolatedRoy(t)
	sid := "acbd0000-1234-1111-2222-000011112222"
	pid := 42
	bg := agentMeta{Kind: "background", Cwd: cwd, ID: "task", SessionID: sid, Pid: &pid, Status: "waiting", State: "blocked"}
	ended := agentMeta{Kind: "background", Cwd: cwd, SessionID: sid, State: "done"}
	history := map[string]bool{sid: true}
	config := projectFile{Links: map[string]string{sid: cwd}}
	for _, tc := range []struct {
		live      []agentMeta
		available bool
		want      string
	}{
		{[]agentMeta{bg}, true, "attach"}, {[]agentMeta{ended}, true, "resume"},
		{nil, false, "observe"}, {nil, true, "resume"},
		{[]agentMeta{bg, bg}, true, "observe"},
		{[]agentMeta{bg, ended}, true, "observe"},
		{[]agentMeta{{Kind: "interactive", Cwd: cwd}}, true, "observe"},
		{[]agentMeta{{Kind: "background", Cwd: cwd, Status: "not-understood"}}, true, "observe"},
	} {
		got, _ := makeSessions(tc.live, tc.available, history, config)
		if len(got) == 0 {
			t.Fatal("unexpectedly empty")
		}
		for _, line := range got {
			if line.action != tc.want {
				t.Fatalf("%+v: got %s, want %s", tc.live, line.action, tc.want)
			}
		}
	}
}
func TestRenderSanitizesOSCAndAvoidsUnchangedRows(t *testing.T) {
	p := &pane{id: "P1", provider: "shell", emu: vt.NewEmulator(55, 9)}
	defer p.emu.Close()
	p.emu.Write([]byte("\x1b]52;c;QUJD\x07\x1b]0;do-not-forward\x07Tiếng Việt"))
	p.version.Store(1)
	m := mux{width: 55, height: 12, spaces: []*space{{id: "W1", tabs: []*tab{{id: "T1", root: &node{p: p}, focus: p}}}}}
	out := m.render()
	if strings.Contains(out, "QUJD") || strings.Contains(out, "do-not-forward") || !strings.Contains(out, "Tiếng Việt") {
		t.Fatal("invalid projection", out)
	}
	if m.render() != "" {
		t.Fatal("unchanged frame retransmitted")
	}
}
