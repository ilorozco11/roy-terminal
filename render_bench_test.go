package main

import (
	"strings"
	"testing"

	vt "roy-terminal/internal/vt"
)

// Measures frame construction after parsing, not PTY throughput or GUI latency.
// Reuse the same fixture on the base and candidate trees with -benchmem.
func BenchmarkRender240x70(b *testing.B) {
	const w, h = 240, 70
	for _, mode := range []string{"unchanged", "sameOutput", "oneRow", "everyRow", "oneRowVietnamese"} {
		b.Run(mode, func(b *testing.B) {
			p := &pane{id: "P1", provider: "shell", emu: vt.NewEmulator(w, h-3)}
			defer p.emu.Close()
			m := &mux{width: w, height: h, spaces: []*space{{id: "W1", tabs: []*tab{{id: "T1", root: &node{p: p}, focus: p}}}}}
			row := strings.Repeat("R", w-1)
			if mode == "oneRowVietnamese" {
				row = strings.Repeat("Giới thiệu ", w/12)
			}
			p.emu.Write([]byte(strings.Repeat(row+"\r\n", h-4)))
			p.version.Store(1)
			m.render()
			changed := 0
			switch mode {
			case "oneRow", "oneRowVietnamese":
				changed = 1
			case "everyRow":
				changed = h - 3
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if mode != "unchanged" {
					p.version.Add(1)
				}
				for y := 0; y < changed; y++ {
					cell := p.emu.CellAt(0, y)
					if cell.Content == "1" {
						cell.Content = "2"
					} else {
						cell.Content = "1"
					}
				}
				m.render()
			}
		})
	}
}
