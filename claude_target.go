package main

import (
	"context"
	"errors"
	"time"
)

// The CLI passes the identity it selected, not its snapshot. Keep this out of
// the public API. The daemon verifies it against its own provider environment.
type claudeTarget struct {
	Source, Short, Project string
	PID                    int
}

var changedClaude = errors.New("Claude session changed or cannot be verified; refresh Session Hub")

func checkClaudeRequest(req request) (hubSnapshot, hubRow, error) {
	var s hubSnapshot
	var r hubRow
	ref := req.Claude
	if ref == nil || len(req.Args) != 2 {
		return s, r, changedClaude
	}
	r.project = ref.Project
	r.sessionLine = sessionLine{provider: ref.Source, id: ref.Short, sid: req.NativeID, pid: ref.PID, cwd: req.Cwd}
	switch {
	case req.Args[0] == "attach" && ref.Source == "background" && req.Args[1] == ref.Short && ref.Short != "":
		r.action = "attach"
	case req.Args[0] == "--resume" && req.Args[1] == req.NativeID && validUUID.MatchString(req.NativeID):
		r.action = "resume"
		if ref.Source == "interactive" && ref.PID > 0 {
			r.action = "focus"
		}
	default:
		return s, r, changedClaude
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := loadProjects()
	if err != nil || d.alias(r.cwd) != r.project {
		return s, r, changedClaude
	}
	var files map[string]bool
	if ref.Source == "history" {
		// CLI searches are not limited to the first 8192 entries. Only retain
		// this target and do the time-sensitive live probe after the scan.
		all, _ := historyIndex(ctx, 0)
		if !all[r.sid] {
			return s, r, changedClaude
		}
		files = map[string]bool{r.sid: true}
	}
	meta, ok := probeClaude(ctx)
	rows, available := makeSessions(meta, ok, files, d)
	s = hubSnapshot{projects: d, sessions: rows, loaded: true, available: available}
	if ctx.Err() != nil || s.validate(r, req.Cwd) != nil {
		return s, r, changedClaude
	}
	return s, r, nil
}

// Match direct interactive clients only by their exact local PID. A wrapper
// may spawn a child, but guessing by directory or launch UUID is unsafe after
// /resume. Attached clients are different processes from the background job,
// so require its original PID and handle, plus UUID if previously known.
func (s hubSnapshot) identity(p *pane) int {
	if !s.available || p.provider != "claude" || p.closed.Load() {
		return -1
	}
	for i, x := range s.sessions {
		if x.pid <= 0 || x.cwd != p.cwd {
			continue
		}
		if p.shortID != "" {
			if x.provider == "background" && x.action == "attach" && x.id == p.shortID &&
				x.pid == p.backgroundPID && (p.nativeID == "" || p.nativeID == x.sid) {
				return i
			}
		} else if x.provider == "interactive" && p.cmd != nil && p.cmd.Process != nil && p.cmd.Process.Pid == x.pid {
			return i
		}
	}
	return -1
}

// Both CLI and Hub activate a verified snapshot here under the mux lock.
// Reconcile every live pane before lookup: two same-directory clients can
// switch conversations while the picker is closed. A stale cached match
// with no live evidence is a conflict, not permission to route input.
func (m *mux) openClaudeTarget(s hubSnapshot, r hubRow) error {
	if !s.available {
		return changedClaude
	}
	for _, w := range m.spaces {
		for _, t := range w.tabs {
			for _, p := range t.root.panes() {
				if i := s.identity(p); i >= 0 && s.sessions[i].sid != "" {
					p.nativeID = s.sessions[i].sid
				}
			}
		}
	}
	p, conflict := m.owner("claude", r.sid, r.id)
	if conflict {
		return changedClaude
	}
	if p != nil {
		i := s.identity(p)
		if i < 0 || p.cwd != r.cwd || (r.pane != "" && p.id != r.pane) {
			return changedClaude
		}
		x := s.sessions[i]
		if x.pid != r.pid || x.sid != r.sid || x.id != r.id || !m.switchTo(p.id) {
			return changedClaude
		}
		return nil
	}
	if r.action != "attach" && r.action != "resume" {
		return changedClaude
	}
	if err := m.launch('c', "claude", r.cwd, r.command(), r.sid); err != nil {
		return err
	}
	if r.action == "attach" {
		m.current().focus.backgroundPID = r.pid
	}
	return nil
}
