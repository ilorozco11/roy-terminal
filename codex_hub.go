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
	// A pane and an observed thread are independent. Neither a previous
	// resume argument nor the launch directory proves they are the same.
	for _, r := range h.codex.rows {
		h.catalog = append(h.catalog, hubRow{key: "codex:" + r.sid, source: "catalog", sessionLine: r})
	}
}
