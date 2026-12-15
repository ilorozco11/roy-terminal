package main

import (
	"fmt"
	uv "roy-terminal/internal/vt"
	"strings"
	"unicode"
)

type frame struct {
	lines      map[[2]int]string
	tiles      []frameTile
	scratch    []byte
	footer     string
	cursor     string
	modes      inputModes
	modesKnown bool
}

type frameTile struct {
	tile
	version uint64
	badge   string
}

// Layout, focus, zoom, scroll and overlay transitions invalidate m.screen.
// On a full repaint publish visibility BEFORE sampling pane versions. Output
// racing a reveal is thus either in the snapshot or schedules a new frame.
func (m *mux) newFrame() *frame {
	f := &frame{lines: make(map[[2]int]string)}
	for _, w := range m.spaces {
		for _, t := range w.tabs {
			for _, p := range t.root.panes() {
				p.hideOutput.Store(true)
			}
		}
	}
	if m.picker == nil && !m.help {
		for _, v := range m.tiles() {
			v.p.hideOutput.Store(false)
			f.tiles = append(f.tiles, frameTile{tile: v})
		}
	}
	return f
}

func safe(s string) string {
	if len(s) == 1 && s[0] >= 32 && s[0] < 127 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return '?'
		}
		return r
	}, s)
}
func bar(label string, w int, color string) string {
	return color + uv.Fit(safe(label), w) + "\x1b[0m"
}
func renderLine(p *pane, y, width int) string {
	return string(appendLine(make([]byte, 0, width+8), p, y, width))
}

func appendLine(b []byte, p *pane, y, width int) []byte {
	var style uv.Style
	for x := 0; x < width; {
		var c *uv.Cell
		if y < 0 {
			c = p.emu.ScrollbackCellAt(x, p.emu.ScrollbackLen()+y)
		} else {
			c = p.emu.CellAt(x, y)
		}
		if c == nil || c.Width <= 0 || c.Width > width-x {
			c = &uv.EmptyCell
		}
		if !style.Equal(&c.Style) {
			b = append(b, c.Style.Diff(&style)...)
			style = c.Style
		}
		if c.Content == "" {
			b = append(b, ' ')
		} else if len(c.Content) == 1 && c.Content[0] >= 32 && c.Content[0] < 127 {
			b = append(b, c.Content[0])
		} else {
			b = append(b, safe(c.Content)...)
		}
		x += max(1, c.Width)
	}
	if !style.IsZero() {
		b = append(b, "\x1b[0m"...)
	}
	return b
}
func (m *mux) render() string {
	if m.current() == nil {
		return ""
	}
	var out strings.Builder
	full := m.screen == nil
	if full {
		m.screen = m.newFrame()
		out.WriteString("\x1b[0m\x1b[2J")
	}
	f := m.screen
	f.projectModes(&out, m)
	put := func(x, y int, line string) {
		key := [2]int{x, y}
		if f.lines[key] == line {
			return
		}
		f.lines[key] = line
		fmt.Fprintf(&out, "\x1b[%d;%dH%s", y, x, line)
	}
	if m.picker != nil {
		m.drawPicker(put)
		if out.Len() == 0 && f.cursor == "" {
			return ""
		}
		f.cursor = ""
		return "\x1b[?25l" + out.String()
	}
	if full {
		put(1, 1, bar(m.heading(), m.width, "\x1b[1;38;5;231;48;5;236m"))
	}
	footer := " ^B  g sessions   ? help   v/- split   Tab focus   c tab   z zoom   q detach"
	if m.note != "" {
		footer = " " + m.note
	}
	if m.prefix {
		footer = " ^B   g sessions  a Claude  o Codex  v/- split  c tab  w spaces  x close  q detach"
	}
	if m.inputHalted {
		footer = " Input stalled; partial input. ^B q to detach and inspect"
	}
	if f.footer != footer {
		f.footer = footer
		put(1, m.height, bar(footer, m.width, "\x1b[38;5;152;48;5;235m"))
	}
	cursor := f.cursor
	if m.help {
		cursor = ""
		for i, l := range []string{
			"  ROY TERMINAL     Prefix: Ctrl+B, then one key",
			"  g         Session Hub: find, focus, attach, resume, choose project",
			"  v / -     Split right / below       Tab         Focus next pane",
			"  + / _     Grow / shrink split       z           Toggle zoom",
			"  c         New tab                   n / p       Next / previous tab",
			"  1..9      Select tab                N / w       New / next workspace",
			"  a / o     Claude / Codex tab        [ / ]       Scroll back / forward",
			"  x         Close pane                q           Detach; roy tui to return",
			"  Ctrl+B    Literal Ctrl+B            ?           This help",
			"  h j k l   Move left/down/up/right   s           Save geometry only",
			"  Any key returns to the terminal.",
		} {
			if i+2 >= m.height {
				break
			}
			put(1, i+2, bar(l, m.width, "\x1b[38;5;159m"))
		}
	} else {
		for i := range f.tiles {
			v := &f.tiles[i]
			p := v.p
			version := p.version.Load()
			if !full && v.version == version {
				continue
			}
			v.version = version
			active := p == m.current().focus
			badge := ""
			if p.closed.Load() {
				badge = "  exited  ^B x"
			} else {
				select {
				case <-p.writeFailed:
					badge = "  input failed  ^B x"
				default:
				}
			}
			if full || badge != v.badge {
				v.badge = badge
				label, color := " "+p.id+" "+p.provider, "\x1b[38;5;253;48;5;238m"
				if active {
					label = " >" + label
					color = "\x1b[1;38;5;232;48;5;115m"
				}
				put(v.x, v.y, bar(label+badge, v.w, color))
			}
			p.mu.Lock()
			offset := 0
			if active {
				offset = min(m.offset, max(0, len(m.frozen)-(v.h-1)))
			}
			for y := 0; y < v.h-1; y++ {
				if offset > 0 {
					put(v.x, v.y+1+y, m.frozen[len(m.frozen)-(v.h-1)-offset+y])
				} else {
					// Compare without allocating a string for every unchanged row.
					// The cache owns a copy; scratch is reused for all visible panes.
					f.scratch = appendLine(f.scratch[:0], p, y, v.w)
					if f.lines[[2]int{v.x, v.y + 1 + y}] != string(f.scratch) {
						put(v.x, v.y+1+y, string(f.scratch))
					}
				}
			}
			if active {
				cursor = ""
				if !p.emu.CursorHidden() && !p.closed.Load() && offset == 0 {
					pos := p.emu.CursorPosition()
					cursor = fmt.Sprintf("\x1b[%d;%dH\x1b[?25h", v.y+1+pos.Y, v.x+pos.X)
				}
			}
			p.mu.Unlock()
		}
	}
	if out.Len() == 0 && cursor == f.cursor {
		return ""
	}
	f.cursor = cursor
	return "\x1b[?25l" + out.String() + cursor
}
