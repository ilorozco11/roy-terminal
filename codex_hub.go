package main

import (
	"context"
	"time"
)

// A snapshot only lives in the open overlay. It never shares Claude's
// identity matching, revalidation or availability state.
type codexCatalog struct {
	rows   []sessionLine
	state  string
	cancel context.CancelFunc
}

func (m *mux) refreshCodex() {
	h := m.picker
	if m.codexBusy {
		if h.codex.cancel == nil {
			h.message = "Previous Codex probe stopping; press o again"
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	m.codexBusy = true
	h.codex = codexCatalog{state: "loading", cancel: cancel}
	m.buildPicker()
	base := h.base
	go func() {
		defer cancel()
		rows, state := probeCodex(ctx, base)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.codexBusy = false
		if m.picker != h || m.closing {
			return
		}
		h.codex = codexCatalog{rows: rows, state: state}
		m.buildPicker()
		m.notify()
	}()
}

func (h *picker) addCodexRows() {
	if len(h.codex.rows) == 0 {
		return
	}
	// A known UUID already in a running Codex pane should have exactly one
	// focus target. Never equate two sessions on the basis of a shared cwd.
	owned := map[string]string{}
	for _, r := range h.catalog {
		if r.pane != "" && r.provider == "codex" && r.sid != "" && r.status != "exited" {
			owned[r.sid] = r.cwd
		}
	}
	for _, r := range h.codex.rows {
		if owned[r.sid] == r.cwd {
			continue
		}
		h.catalog = append(h.catalog, hubRow{key: "codex:" + r.sid, source: "catalog", sessionLine: r})
	}
}
