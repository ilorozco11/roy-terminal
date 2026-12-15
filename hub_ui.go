package main

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The overlay consumes its entire input packet. In particular, trailing
// keystrokes after Enter or Esc are never forwarded to an approval prompt.
func (m *mux) pickerInput(data []byte) bool {
	h := m.picker
	m.notify()
	if h.escape != nil {
		h.escape.Stop()
		h.escape = nil
		data = append(append([]byte(nil), h.pending...), data...)
		h.pending = nil
	}
	reset := func() {
		h.rows = h.rows[:0]
		h.moved = false
		h.message = ""
		m.filterPicker()
	}
	for len(data) > 0 {
		k := data[0]
		data = data[1:]
		if h.prefix {
			h.prefix = false
			if k == 'q' || k == 'd' || k == 'Q' {
				m.closePicker()
				return true
			}
			if k == 'g' {
				m.closePicker()
			}
			return false
		}
		step := 0
		switch k {
		case 3:
			m.closePicker()
			return false
		case 2:
			h.prefix = true
			continue
		case 27:
			if h.checking {
				m.closePicker()
				return false
			}
			// A split CSI arrow or SS3 arrow may arrive in multiple reads.
			if len(data) == 0 || len(data) == 1 && (data[0] == '[' || data[0] == 'O') {
				h.pending = append([]byte{27}, data...)
				var tm *time.Timer
				tm = time.AfterFunc(40*time.Millisecond, func() {
					m.mu.Lock()
					defer m.mu.Unlock()
					if m.picker == h && h.escape == tm {
						m.closePicker()
					}
				})
				h.escape = tm
				return false
			}
			if data[0] != '[' && data[0] != 'O' {
				m.closePicker()
				return false
			}
			switch data[1] {
			case 'A':
				step = -1
			case 'B':
				step = 1
			default:
				return false
			}
			data = data[2:]
		}
		if h.checking {
			return false
		}
		if step != 0 {
			h.move(step)
			continue
		}
		switch k {
		case '\r', '\n':
			m.activatePicker()
			return false
		case 18:
			m.refreshPicker(nil)
			continue
		case '\t':
			h.search = !h.search
			continue
		}
		if h.search {
			switch {
			case k == 8 || k == 127:
				_, n := utf8.DecodeLastRuneInString(h.query)
				h.query = h.query[:len(h.query)-n]
			case k == 21:
				h.query = ""
			case k >= 32:
				n := 0
				for n < len(data) && data[n] >= 32 && data[n] != 127 {
					n++
				}
				if len(h.query)+1+n <= 160 {
					h.query += string([]byte{k}) + string(data[:n])
				}
				data = data[n:]
			default:
				continue
			}
			reset()
			continue
		}
		switch k {
		case 'j':
			h.move(1)
		case 'k':
			h.move(-1)
		case '/':
			h.search = true
			h.query = ""
			reset()
		case 'b', 'w', 'i', 'd', 'a':
			h.filter = map[byte]string{'b': "blocked", 'w': "working", 'i': "idle", 'd': "done"}[k]
			if k == 'a' {
				h.query = ""
				h.provider = ""
			}
			reset()
		case 'o':
			h.provider, h.query, h.filter = "", "", "codex"
			reset()
			m.refreshCodex()
		case 'C', 'O':
			h.provider = "claude"
			if k == 'O' {
				h.provider = "codex"
			}
			h.query, h.filter = "", ""
			reset()
		case 'r':
			m.refreshPicker(nil)
		case 'q':
			m.closePicker()
			return false
		}
	}
	return false
}

func (h *picker) move(step int) {
	h.moved = false
	h.message = ""
	h.pos = max(0, min(len(h.rows)-1, h.pos+step))
}

func (m *mux) activatePicker() {
	h := m.picker
	r, ok := h.selection()
	if !ok {
		h.message = "No match"
		return
	}
	if h.moved {
		h.moved = false
		h.message = "Check selection; Enter to confirm"
		return
	}
	switch r.action {
	case "focus":
		if r.provider == "claude" && r.pid > 0 && (r.sid != "" || r.id != "") {
			m.refreshPicker(&r)
		} else if m.switchTo(r.pane) {
			m.closePicker()
		}
	case "new":
		// Re-read the project registry, and reject changed aliases, vanished
		// directories or symlink substitutions before launching the provider.
		if r.cwd != h.base {
			d, err := loadProjects()
			path, lookupErr := d.lookup(r.project)
			if err != nil || lookupErr != nil || path != r.cwd {
				h.message = "Project changed. Refresh with r"
				return
			}
		}
		if _, err := checkedPath(r.cwd); err != nil {
			h.message = "Launch directory unavailable"
			return
		}
		if err := m.add('c', r.provider, r.cwd, nil); err != nil {
			h.message = safe(err.Error())
			return
		}
		m.closePicker()
	case "attach", "resume":
		h.message = ""
		m.refreshPicker(&r)
	case "bind":
		h.message = "Use roy bind " + r.sid + " PROJECT in a shell, then refresh"
	default:
		if r.tool() == "codex" {
			h.message = "Codex history only: use original CLI or roy codex-resume UUID PROJECT"
			return
		}
		h.message = "Observe only: use original terminal or register project and refresh"
	}
}

func (m *mux) drawPicker(put func(int, int, string)) {
	h := m.picker
	line := func(y int, text, style string) { put(1, y, bar(text, m.width, style)) }
	const normal = "\x1b[38;5;250m"
	const accent = "\x1b[1;38;5;232;48;5;115m"
	const dim = "\x1b[38;5;152;48;5;235m"
	state := "Claude local"
	switch {
	case h.checking:
		state = "Rechecking Claude..."
	case h.snap.loaded && !h.snap.available:
		state = "Claude unavailable: focus only"
	case h.loading || !h.snap.loaded:
		state = "Refreshing Claude..."
	}
	if h.snap.loaded && !h.snap.complete {
		state += " | history partial"
	}
	if h.codex.state != "" {
		state += " | Codex " + h.codex.state
	}
	if h.provider != "" {
		state = "New " + h.provider + " | choose launch directory (not shell cd)"
	}
	line(1, " Session Hub   "+state, accent)
	filter := h.filter
	if filter == "" {
		filter = "all"
	}
	query := "/" + h.query
	if h.search {
		query += "_"
	}
	line(2, fmt.Sprintf(" %d/%d  %s  %s", min(h.pos+1, len(h.rows)), len(h.rows), filter, query), dim)
	height := m.height - 5
	top := max(0, min(h.pos-height/2, len(h.rows)-height))
	for n := 0; n < height; n++ {
		i := top + n
		label, style := "", normal
		if i < len(h.rows) {
			r := h.rows[i]
			mark := " "
			if i == h.pos {
				mark = ">"
				style = accent
			} else if inFilter("blocked", r.status) {
				style = "\x1b[1;38;5;221m"
			}
			label = fmt.Sprintf("%s %-7s %-8s %-9s %-8s %s %s %s %s", mark, r.action, r.status, r.source, r.tool(), r.project, r.id, r.sid, r.reason)
			if r.action == "new" {
				label += r.cwd
			}
		} else if i == 0 {
			label = " No matching sessions"
		}
		line(n+3, label, style)
	}
	detail, path := "", ""
	if r, ok := h.selection(); ok {
		detail = strings.TrimSpace(strings.Join([]string{r.action, r.reason, r.id, r.sid}, " "))
		path = "Launch dir: " + r.cwd
		if r.pane == "" && r.action != "new" {
			path = "Project: " + r.cwd
		}
		if r.cwd == "" {
			path = "No project linked; use roy bind UUID PROJECT"
		}
	}
	if h.message != "" {
		detail = h.message
	}
	line(m.height-2, " "+detail, normal)
	line(m.height-1, " "+path, dim)
	help := " / search   j/k move   Enter open   r Claude   o Codex   C/O new   Esc back   b/w/i/d/a filter"
	if h.prefix {
		help = " ^B q detach    ^B g close"
	} else if h.search {
		help = " Up/Down move   Enter open   Tab end search   Ctrl+U clear   Ctrl+R refresh   Esc close"
	}
	line(m.height, help, dim)
}
