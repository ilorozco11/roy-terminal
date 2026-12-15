package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const hubRefresh = 5 * time.Second

// Hub snapshots contain only Claude's public status fields plus filenames.
// Separate these from SessionRow (the dashboard allowlist). Never export
// provider titles, conversation identifiers or absolute paths through v1.
type hubSnapshot struct {
	projects                    projectFile
	sessions                    []sessionLine
	loaded, available, complete bool
}

type hubRow struct {
	key, pane, source, project, match string
	sessionLine
}
type picker struct {
	snap                                     hubSnapshot
	base                                     string // the opening pane's launch directory, NOT the shell's current cwd
	query, filter, message, provider         string
	search, loading, checking, moved, prefix bool
	rows, catalog                            []hubRow
	pos                                      int
	cancel                                   context.CancelFunc
	timer, escape                            *time.Timer
	pending                                  []byte
}

// Only one worker at a time per daemon, including across closing / reopening
// the overlay. Never run the CLI or scan history while holding m.mu.
func (m *mux) openPicker() {
	m.picker = &picker{base: m.current().focus.cwd}
	m.screen = nil
	m.buildPicker()
	m.refreshPicker(nil)
	m.notify()
}
func (m *mux) closePicker() {
	h := m.picker
	if h == nil {
		return
	}
	if h.cancel != nil {
		h.cancel()
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	if h.escape != nil {
		h.escape.Stop()
	}
	m.picker = nil
	m.screen = nil
	m.notify()
}

func readHub(ctx context.Context) hubSnapshot {
	d, err := loadProjects()
	if err != nil {
		d = projectFile{}
	}
	entries, complete := historyIndex(ctx, 8192)
	meta, available := probeClaude(ctx)
	sessions, ok := makeSessions(meta, available, entries, d)
	return hubSnapshot{d, sessions, true, ok && err == nil, complete}
}

func (m *mux) refreshPicker(action *hubRow) {
	h := m.picker
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if m.probeBusy {
		if action != nil {
			h.message = "Refresh in progress; press Enter again"
		}
		return
	}
	m.probeBusy = true
	h.loading = true
	h.checking = action != nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	h.cancel = cancel
	base := h.base
	go func() {
		defer cancel()
		snap := readHub(ctx)
		var err error
		if action != nil {
			err = snap.validate(*action, base)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.probeBusy = false
		if m.picker != h || m.closing {
			if !m.closing && m.picker != nil {
				m.refreshPicker(nil)
			}
			return
		}
		h.cancel = nil
		h.loading = false
		h.checking = false
		h.snap = snap
		if action != nil {
			if err == nil && ctx.Err() == nil {
				err = m.launch('c', "claude", action.cwd, action.command(), action.sid)
				if err == nil {
					m.closePicker()
					return
				}
			}
			h.message = "Session changed or unavailable; refresh and check project"
		}
		m.buildPicker()
		m.notify()
		h.timer = time.AfterFunc(hubRefresh, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.picker == h && !m.closing && !m.probeBusy {
				m.refreshPicker(nil)
				m.notify()
			}
		})
	}()
}

func (s hubSnapshot) validate(r hubRow, base string) error {
	denied := errors.New("session is no longer eligible")
	if !s.available || (r.action != "attach" && r.action != "resume") || !s.trusted(r.cwd, base) || s.projects.alias(r.cwd) != r.project {
		return denied
	}
	for _, live := range s.sessions {
		if live.action == r.action && live.provider == r.provider && live.pid == r.pid && live.id == r.id && live.sid == r.sid && live.cwd == r.cwd {
			_, err := checkedPath(live.cwd)
			return err
		}
	}
	return denied
}

func (s hubSnapshot) trusted(path, base string) bool {
	return path != "" && (path == base || s.projects.alias(path) != "")
}
func (r hubRow) command() []string {
	if r.action == "attach" {
		return []string{"attach", r.id}
	}
	return []string{"--resume", r.sid}
}

// A live process is stronger proof than its previous conversation's
// filename or launch UUID, e.g. after /resume switches from A to B.
func pickIdentity(p *pane, sessions []sessionLine, consumed []bool) int {
	best, score := -1, 0
	for i, x := range sessions {
		if consumed[i] || x.cwd != p.cwd && x.provider != "history" {
			continue
		}
		rank := 0
		switch {
		case x.provider == "interactive" && x.pid > 0 && p.cmd != nil && p.cmd.Process != nil && p.cmd.Process.Pid == x.pid:
			rank = 3
		case x.sid != "" && x.sid == p.nativeID, x.id != "" && x.id == p.shortID && (x.sid == "" || p.nativeID == ""):
			rank = 2
			if x.provider == "history" {
				rank = 1
			}
		default:
			continue
		}
		if rank > score {
			best, score = i, rank
		} else if rank == score {
			best = -1
		}
	}
	return best
}

func (m *mux) managedRows(s hubSnapshot, aliases map[string]string) []hubRow {
	var rows []hubRow
	consumed := make([]bool, len(s.sessions))
	// A previously unidentified attached job can acquire a sessionId. A
	// direct interactive Claude can also change conversation via /resume.
	// Link only unique, matching handles or exact live child process IDs.
	for _, w := range m.spaces {
		for _, t := range w.tabs {
			for _, p := range t.root.panes() {
				r := hubRow{key: "pane:" + p.id, pane: p.id, source: w.id + "/" + t.id + "/" + p.id,
					sessionLine: sessionLine{provider: p.provider, status: p.status(), cwd: p.cwd, action: "focus", sid: p.nativeID, id: p.shortID}}
				if p.provider == "claude" && !p.closed.Load() {
					match := pickIdentity(p, s.sessions, consumed)
					if match >= 0 {
						x := s.sessions[match]
						consumed[match] = true
						if x.provider != "history" && s.available {
							r.status, r.reason = x.status, x.reason
							if x.sid != "" {
								r.sid = x.sid
								p.nativeID = x.sid
							}
							if x.id != "" {
								r.id = x.id
								p.shortID = x.id
							}
						}
					}
				}
				rows = append(rows, r)
			}
		}
	}
	for i, x := range s.sessions {
		if consumed[i] {
			continue
		}
		if !s.available || x.action != "bind" && x.cwd != m.picker.base && aliases[x.cwd] == "" {
			x.action = "observe"
		}
		k := fmt.Sprintf("%s/%s/%s/%d/%s", x.provider, x.id, x.sid, x.pid, x.cwd)
		rows = append(rows, hubRow{key: k, source: x.provider, sessionLine: x})
	}
	return rows
}

func (h *picker) selection() (hubRow, bool) {
	if h.pos < 0 || h.pos >= len(h.rows) {
		return hubRow{}, false
	}
	return h.rows[h.pos], true
}

// Precompute searchable strings once per snapshot rather than rejoining
// thousands of project names and UUIDs for each keystroke.
func (m *mux) buildPicker() {
	h := m.picker
	aliases := make(map[string]string, len(h.snap.projects.Projects))
	for _, p := range h.snap.projects.Projects {
		if aliases[p.Cwd] == "" {
			aliases[p.Cwd] = p.Name
		}
	}
	h.catalog = m.managedRows(h.snap, aliases)
	for i := range h.catalog {
		r := &h.catalog[i]
		r.project = aliases[r.cwd]
		r.match = strings.ToLower(strings.Join([]string{r.source, r.pane, r.tool(), r.action, r.status, r.project, r.cwd, r.id, r.sid, r.reason}, " "))
	}
	m.filterPicker()
}

func (r hubRow) tool() string {
	if r.pane == "" && r.action != "new" {
		return "claude"
	}
	return r.provider
}

func (m *mux) filterPicker() {
	h := m.picker
	selected, had := h.selection()
	h.pos = 0
	h.rows = h.rows[:0]
	query := strings.ToLower(h.query)
	found := false
	include := func(r hubRow) {
		if !inFilter(h.filter, r.status) || !strings.Contains(r.match, query) {
			return
		}
		if had && r.key == selected.key || !had && h.query == "" && r.pane == m.current().focus.id {
			h.pos = len(h.rows)
			found = true
		}
		h.rows = append(h.rows, r)
	}
	if h.provider == "" {
		for _, r := range h.catalog {
			include(r)
		}
	} else {
		add := func(src, name, path string) {
			include(hubRow{key: src + ":" + name + ":" + path, project: name, source: src, match: strings.ToLower(name + " " + path), sessionLine: sessionLine{provider: h.provider, cwd: path, action: "new"}})
		}
		add("launch dir", h.snap.projects.alias(h.base), h.base)
		for _, p := range h.snap.projects.Projects {
			if p.Cwd != h.base {
				add("project", p.Name, p.Cwd)
			}
		}
	}
	if had && !found {
		h.moved = true
		h.message = "Selection changed: choose again"
	}
}

func inFilter(filter, status string) bool {
	switch filter {
	case "blocked":
		return status == "blocked" || status == "waiting"
	case "working":
		return status == "busy" || status == "working"
	case "done":
		return status == "done" || status == "failed" || status == "stopped" || status == "exited"
	default:
		return filter == "" || filter == status
	}
}
