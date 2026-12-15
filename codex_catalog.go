package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Only an explicit request in the Hub starts a local, short-lived stdio
// client. No cloud listing, thread/read, turn, resume, or transcript fallback.
// Protocol: https://learn.chatgpt.com/docs/app-server
const codexPageSize = 50

// Match the generated schema we checked with 0.172.0-alpha.2. Older servers
// can silently ignore useStateDbOnly/currentAccountOnly; do not list on them.
var codexAgentVersion = regexp.MustCompile(`^roy_terminal/0\.([0-9]+)\.[0-9]+([+-][0-9A-Za-z.-]+)?( |$)`)

// Never decode title, preview, turns, rollout path, Git origin, raw error
// text or runtime status. A separate server cannot attest to another PTY.
type codexThread struct {
	ID, Cwd, Source string
	Ephemeral       *bool
	UpdatedAt       int64
}
type codexResult struct {
	UserAgent  string
	Data       []codexThread
	NextCursor *string
}

func codexReply(s *bufio.Scanner, id int) (*codexResult, bool) {
	for s.Scan() {
		var msg struct {
			ID     *int
			Method string
			Result *codexResult
			Error  *struct{}
		}
		if json.Unmarshal(s.Bytes(), &msg) != nil {
			return nil, false
		}
		if msg.ID == nil && msg.Method != "" {
			continue // unsolicited notification
		}
		if msg.ID == nil || *msg.ID != id || msg.Method != "" || msg.Error != nil || msg.Result == nil {
			return nil, false
		}
		return msg.Result, true
	}
	return nil, false
}

func codexList(in io.Writer, out io.Reader, dirs []string) ([]sessionLine, string) {
	const unavailable = "unavailable"
	const maxBytes = 2 << 20
	s := bufio.NewScanner(io.LimitReader(out, maxBytes))
	s.Buffer(make([]byte, 8192), maxBytes)
	if _, err := io.WriteString(in, `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"roy_terminal","version":"`+version+`"}}}`+"\n"); err != nil {
		return nil, unavailable
	}
	init, ok := codexReply(s, 1)
	if !ok {
		return nil, unavailable
	}
	v := codexAgentVersion.FindStringSubmatch(init.UserAgent)
	if len(v) < 2 {
		return nil, "unsupported"
	}
	if minor, err := strconv.Atoi(v[1]); err != nil || minor < 172 {
		return nil, "unsupported"
	}
	// Bound the outgoing request, too. Never fall back to an unscoped list.
	if len(dirs) == 0 {
		return nil, unavailable
	}
	request, err := json.Marshal(map[string]any{
		"id": 2, "method": "thread/list",
		"params": map[string]any{
			"useStateDbOnly": true, "currentAccountOnly": true, "cwd": dirs,
			"limit": codexPageSize, "sortKey": "updated_at", "archived": false,
			"sourceKinds": []string{"cli"}, "modelProviders": []string{},
		},
	})
	if err != nil || len(request) > 64<<10 {
		return nil, unavailable
	}
	if _, err = io.WriteString(in, `{"method":"initialized","params":{}}`+"\n"); err != nil {
		return nil, unavailable
	}
	if _, err = in.Write(append(request, '\n')); err != nil {
		return nil, unavailable
	}
	page, ok := codexReply(s, 2)
	if !ok || page.Data == nil || len(page.Data) > codexPageSize {
		return nil, unavailable
	}
	allowed, seen := map[string]bool{}, map[string]bool{}
	for _, cwd := range dirs {
		allowed[cwd] = true
	}
	state := "indexed"
	if page.NextCursor != nil {
		state = "partial"
	}
	var rows []sessionLine
	for _, item := range page.Data {
		sid := strings.ToLower(item.ID)
		if !allowed[item.Cwd] || item.Source != "cli" || item.Ephemeral == nil || *item.Ephemeral ||
			!validUUID.MatchString(sid) || seen[sid] || item.UpdatedAt <= 0 || item.UpdatedAt > 253402300799 {
			state = "partial"
			continue
		}
		seen[sid] = true
		rows = append(rows, sessionLine{provider: "codex", status: "unknown", action: "observe",
			sid: sid, cwd: item.Cwd, reason: "updated " + time.Unix(item.UpdatedAt, 0).Local().Format("2006-01-02 15:04")})
	}
	if state == "indexed" && len(rows) == 0 {
		state = "empty"
	}
	return rows, state
}

func probeCodex(ctx context.Context, base string) ([]sessionLine, string) {
	const unavailable = "unavailable"
	d, err := loadProjects()
	if err != nil || !validPath(base) {
		return nil, unavailable
	}
	dirs := []string{base}
	seen := map[string]bool{base: true}
	for _, p := range d.Projects {
		if !seen[p.Cwd] {
			dirs = append(dirs, p.Cwd)
			seen[p.Cwd] = true
		}
	}
	exe, args, err := commandSpec("codex", []string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"})
	if err != nil {
		return nil, unavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := exec.CommandContext(ctx, exe, args...)
	if c.Dir, err = os.UserHomeDir(); err != nil {
		return nil, unavailable
	}
	// Do not forward shell secrets, Roy tokens or provider API keys.
	c.Env = []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "HOME", "USERPROFILE", "CODEX_HOME", "PATH", "PATHEXT", "SYSTEMROOT", "SYSTEMDRIVE", "WINDIR",
			"LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "TEMP", "TMP", "TMPDIR", "LANG":
			c.Env = append(c.Env, entry)
		}
	}
	in, err := c.StdinPipe()
	if err != nil {
		return nil, unavailable
	}
	defer in.Close()
	out, err := c.StdoutPipe()
	if err != nil || c.Start() != nil {
		return nil, unavailable
	}
	// Bound both directions even if a child inherited one of the pipes.
	stop := context.AfterFunc(ctx, func() { in.Close(); out.Close() })
	defer stop()
	rows, state := codexList(in, out, dirs)
	in.Close()
	out.Close()
	if state == unavailable || state == "unsupported" {
		cancel()
		_ = c.Wait()
		return nil, state
	}
	if c.Wait() != nil || ctx.Err() != nil {
		return nil, unavailable
	}
	return rows, state
}
