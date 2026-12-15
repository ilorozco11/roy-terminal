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
	dirs, e := os.ReadDir(filepath.Join(root, "projects"))
	if e != nil {
		return out, os.IsNotExist(e)
	}
	complete := true
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, e := os.ReadDir(filepath.Join(root, "projects", d.Name()))
		if e != nil {
			complete = false
			continue
		}
		for _, f := range files {
			if !f.Type().IsRegular() {
				continue
			}
			sid, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if ok && validUUID.MatchString(sid) {
				out[strings.ToLower(sid)] = true
			}
		}
	}
	return out, complete
}

type agentMeta struct {
	Kind, ID, SessionID, Cwd, Status, State string
	Pid                                     *int
}
type sessionLine struct{ provider, status, action, id, sid, cwd string }

func probeClaude() ([]agentMeta, bool) {
	exe, launch, e := commandSpec("claude", []string{"agents", "--json", "--all"})
	if e != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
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
	if c.Wait() != nil || ctx.Err() != nil || json.Unmarshal(data, &records) != nil || records == nil {
		return nil, false
	}
	return records, true
}
func makeSessions(agents []agentMeta, available bool, history map[string]bool, d projectFile) ([]sessionLine, bool) {
	var out []sessionLine
	counts, shorts, unknown := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, a := range agents {
		a.SessionID = strings.ToLower(a.SessionID)
		if (a.Kind != "interactive" && a.Kind != "background") || !validPath(a.Cwd) ||
			(a.SessionID != "" && !validUUID.MatchString(a.SessionID)) ||
			(a.Kind == "background" && a.ID != "" && !validAlias.MatchString(a.ID)) ||
			(a.Pid != nil && *a.Pid < 1) || !slices.Contains([]string{"", "idle", "waiting", "busy"}, a.Status) ||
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
		if status == "" {
			status = a.State
		}
		if status == "" {
			status = "unknown"
		}
		out = append(out, sessionLine{a.Kind, status, action, a.ID, a.SessionID, a.Cwd})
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
		out = append(out, sessionLine{"history", "unknown", op, "", sid, cwd})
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
	live, ok := probeClaude()
	rows, ok := makeSessions(live, ok, files, d)
	if !complete {
		fmt.Fprintln(os.Stderr, "History incomplete.")
	}
	if !ok {
		fmt.Fprintln(os.Stderr, "Live view unavailable or incomplete. Claude resume/attach disabled.")
	}
	if op == "list" {
		for _, r := range rows {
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
	if len(matches) != 1 || matches[0].action != op {
		return errors.New("no unique eligible session; use roy list")
	}
	r := matches[0]
	here, e := os.Getwd()
	if e != nil {
		return e
	}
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
	return attachClient(request{Action: "tui", Provider: "claude", Cwd: path, Args: command})
}
