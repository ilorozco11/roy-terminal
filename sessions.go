package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Read entry names only. Never open a session transcript, infer a cwd by
// decoding a folder name, or treat a missing live snapshot as permission.
func historyIDs() (map[string]bool, bool) {
	return historyIndex(context.Background(), 0)
}

// Limit *directory entries visited*, not just matching transcripts. Reading
// in batches avoids materializing an unbounded directory in the hub. A zero
// budget preserves full history search for explicit CLI operations.
func historyIndex(ctx context.Context, limit int) (map[string]bool, bool) {
	out := map[string]bool{}
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return out, false
		}
		root = filepath.Join(home, ".claude")
	}
	if !validPath(root) {
		return out, false
	}
	path := filepath.Join(root, "projects")
	parent, e := os.Open(path)
	if e != nil {
		return out, os.IsNotExist(e)
	}
	defer parent.Close()
	complete := true
	seen := 0
	scan := func(dir *os.File, visit func(os.DirEntry)) {
		for ctx.Err() == nil && (limit == 0 || seen < limit) {
			items, err := dir.ReadDir(128)
			for _, entry := range items {
				if ctx.Err() != nil || (limit != 0 && seen >= limit) {
					complete = false
					return
				}
				seen++
				visit(entry)
			}
			if err != nil {
				if err != io.EOF {
					complete = false
				}
				return
			}
		}
		complete = false
	}
	scan(parent, func(d os.DirEntry) {
		if !d.IsDir() {
			return
		}
		files, err := os.Open(filepath.Join(path, d.Name()))
		if err != nil {
			complete = false
			return
		}
		defer files.Close()
		scan(files, func(f os.DirEntry) {
			if !f.Type().IsRegular() {
				return
			}
			sid, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if ok && validUUID.MatchString(sid) {
				out[strings.ToLower(sid)] = true
			}
		})
	})
	return out, complete
}

type agentMeta struct {
	Kind, ID, SessionID, Cwd, Status, State, WaitingFor string
	Pid                                                 *int
}
type sessionLine struct {
	provider, status, action, id, sid, cwd, reason string
	pid                                            int
}

func probeClaude(parent context.Context) ([]agentMeta, bool) {
	exe, launch, e := commandSpec("claude", []string{"agents", "--json", "--all"})
	if e != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, launch...)
	c.Dir, e = os.UserHomeDir()
	if e != nil {
		return nil, false
	}
	c.Env = paneEnvironment()
	out, e := c.StdoutPipe()
	if e != nil || c.Start() != nil {
		return nil, false
	}
	// Limit the read and wait even if a provider leaves its pipe open.
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			out.Close()
		case <-done:
		}
	}()
	data, e := io.ReadAll(io.LimitReader(out, (4<<20)+1))
	close(done)
	if e != nil || len(data) > 4<<20 {
		cancel()
		_ = c.Wait()
		return nil, false
	}
	var records []agentMeta
	if c.Wait() != nil || ctx.Err() != nil || json.Unmarshal(data, &records) != nil || records == nil || len(records) > 4096 {
		return nil, false
	}
	return records, true
}
func makeSessions(agents []agentMeta, available bool, history map[string]bool, d projectFile) ([]sessionLine, bool) {
	var out []sessionLine
	counts, shorts, unknown := map[string]int{}, map[string]int{}, map[string]bool{}
	seenPID := make(map[int]bool)
	for _, a := range agents {
		if a.Pid != nil && a.Kind == "interactive" {
			// Two identities for the same process cannot be safely reconciled.
			if seenPID[*a.Pid] {
				available = false
			}
			seenPID[*a.Pid] = true
		}
		a.SessionID = strings.ToLower(a.SessionID)
		if (a.Kind != "interactive" && a.Kind != "background") || !validPath(a.Cwd) ||
			(a.SessionID != "" && !validUUID.MatchString(a.SessionID)) ||
			(a.Kind == "background" && a.ID != "" && !validAlias.MatchString(a.ID)) ||
			(a.Pid != nil && *a.Pid < 1) || !slices.Contains([]string{"", "idle", "waiting", "busy"}, a.Status) ||
			(a.Kind == "interactive" && a.State != "") ||
			(a.Kind == "background" && !slices.Contains([]string{"", "working", "blocked", "done", "failed", "stopped"}, a.State)) {
			available = false
			continue
		}
		if a.SessionID != "" {
			counts[a.SessionID]++
		} else {
			unknown[a.Cwd] = true
		}
		if a.Kind != "background" {
			a.ID = ""
		}
		if a.ID != "" {
			shorts[a.ID]++
		}
		action := "observe"
		if a.Kind == "background" {
			if a.Pid != nil && a.ID != "" {
				action = "attach"
			} else if a.Pid == nil && a.Status == "" && slices.Contains([]string{"done", "failed", "stopped"}, a.State) && a.SessionID != "" {
				action = "resume"
			}
		}
		status := a.Status
		if a.State == "blocked" {
			status = "blocked"
		} else if status != "waiting" && a.State != "" {
			status = a.State
		}
		reason := ""
		if (status == "waiting" || status == "blocked") && slices.Contains([]string{"permission prompt", "input needed", "sandbox request", "worker request", "dialog open"}, a.WaitingFor) {
			reason = a.WaitingFor
		}
		pid := 0
		if a.Pid != nil {
			pid = *a.Pid
		}
		if status == "" {
			status = "unknown"
		}
		out = append(out, sessionLine{a.Kind, status, action, a.ID, a.SessionID, a.Cwd, reason, pid})
	}
	for sid := range history {
		if counts[sid] > 0 {
			continue
		}
		cwd := d.Links[sid]
		op := "bind"
		if cwd != "" {
			op = "resume"
		}
		out = append(out, sessionLine{provider: "history", status: "unknown", action: op, sid: sid, cwd: cwd})
	}
	for i, r := range out {
		if r.action != "bind" && (!available || counts[r.sid] > 1 || shorts[r.id] > 1 || (r.action == "resume" && unknown[r.cwd])) {
			out[i].action = "observe"
		}
	}
	rank := func(r sessionLine) int {
		if r.status == "waiting" || r.status == "blocked" {
			return 0
		}
		if r.provider == "history" {
			return 2
		}
		return 1
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := rank(out[i]), rank(out[j])
		if a != b {
			return a < b
		}
		return out[i].sid < out[j].sid
	})
	return out, available
}
func claudeSessions(d projectFile, args []string) error {
	op := args[0]
	id := ""
	if len(args) > 1 {
		id = args[1]
	}
	if len(args) > 2 || op == "attach" && !validAlias.MatchString(id) || op == "resume" && !validUUID.MatchString(id) {
		return errors.New("use roy list [query], attach SHORT_ID or resume UUID")
	}
	files, complete := historyIDs()
	live, ok := probeClaude(context.Background())
	rows, ok := makeSessions(live, ok, files, d)
	if !complete {
		fmt.Fprintln(os.Stderr, "History incomplete.")
	}
	if !ok {
		fmt.Fprintln(os.Stderr, "Live view unavailable or incomplete. Claude resume/attach disabled.")
	}
	here, e := os.Getwd()
	if e != nil {
		return e
	}
	if op == "list" {
		for _, r := range rows {
			if r.action != "bind" && r.cwd != here && d.alias(r.cwd) == "" {
				r.action = "observe"
			}
			line := strings.Join([]string{r.provider, r.status, r.action, r.id, r.sid, d.alias(r.cwd), safe(r.cwd)}, "  ")
			if strings.Contains(strings.ToLower(line), strings.ToLower(id)) {
				fmt.Println(line)
			}
		}
		return nil
	}
	if !ok {
		return errors.New("no trustworthy live snapshot")
	}
	var matches []sessionLine
	for _, r := range rows {
		if op == "resume" && strings.EqualFold(id, r.sid) || op == "attach" && r.id == id {
			matches = append(matches, r)
		}
	}
	// A live interactive session may only be focused if the daemon proves
	// it owns that exact PID. It must never start a duplicate process.
	if len(matches) != 1 || (matches[0].action != op &&
		!(op == "resume" && matches[0].provider == "interactive" && matches[0].pid > 0)) {
		return errors.New("no unique eligible session; use roy list")
	}
	r := matches[0]
	if d.alias(r.cwd) == "" && r.cwd != here {
		return errors.New("untrusted directory; register the project first")
	}
	path, e := checkedPath(r.cwd)
	if e != nil {
		return e
	}
	command := []string{"attach", r.id}
	if op == "resume" {
		command = []string{"--resume", r.sid}
	}
	return attachClient(request{Action: "tui", Provider: "claude", Cwd: path, Args: command, NativeID: r.sid,
		Claude: &claudeTarget{Source: r.provider, Short: r.id, PID: r.pid, Project: d.alias(r.cwd)}})
}
