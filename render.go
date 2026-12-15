package main

import (
	"fmt"
	uv "github.com/charmbracelet/ultraviolet"
	"strings"
	"unicode"
)

type frame struct {
	lines      map[[2]int]string
	versions   map[*pane]uint64
	cursor     string
	modes      inputModes
	modesKnown bool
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
	// Handle non-ASCII project names as terminal columns, not bytes.
	if strings.IndexFunc(label, func(r rune) bool { return r > 126 }) >= 0 {
		text := safe(label)
		width := uv.NewStyledString(text).UnicodeWidth()
		if width > w {
			runes := []rune(text)
			lo, hi := 0, len(runes)
			for lo < hi {
				mid := (lo + hi + 1) / 2
				if uv.NewStyledString(string(runes[:mid])).UnicodeWidth() <= w-1 {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			text = string(runes[:lo]) + "…"
			width = uv.NewStyledString(text).UnicodeWidth()
		}
		return color + text + strings.Repeat(" ", max(0, w-width)) + "\x1b[0m"
	}
	var b strings.Builder
	b.WriteString(color)
	for _, r := range label {
		if w <= 0 {
			break
		}
		if r < 32 || r > 126 {
			r = '?'
		}
		b.WriteRune(r)
		w--
	}
	b.WriteString(strings.Repeat(" ", w))
	b.WriteString("\x1b[0m")
	return b.String()
}
func renderLine(p *pane, y, width int) string {
	var b strings.Builder
	b.Grow(width + 8)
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
			b.WriteString(c.Style.Diff(&style))
			style = c.Style
		}
		if c.Content == "" {
			b.WriteByte(' ')
		} else {
			b.WriteString(safe(c.Content))
		}
		x += max(1, c.Width)
	}
	if !style.IsZero() {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
func (m *mux) render() string {
	if m.current() == nil {
		return ""
	}
	var out strings.Builder
	if m.screen == nil {
		m.screen = &frame{lines: map[[2]int]string{}, versions: map[*pane]uint64{}}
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
	put(1, 1, bar(m.heading(), m.width, "\x1b[1;38;5;231;48;5;236m"))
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
	put(1, m.height, bar(footer, m.width, "\x1b[38;5;152;48;5;235m"))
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
		for _, v := range m.tiles() {
			p := v.p
			version := p.version.Load()
			if f.versions[p] == version {
				continue
			}
			f.versions[p] = version
			active := p == m.current().focus
			label, color := " "+p.id+" "+p.provider, "\x1b[38;5;253;48;5;238m"
			if active {
				label = " >" + label
				color = "\x1b[1;38;5;232;48;5;115m"
			}
			if p.closed.Load() {
				label += "  exited  ^B x"
			} else {
				select {
				case <-p.writeFailed:
					label += "  input failed  ^B x"
				default:
				}
			}
			put(v.x, v.y, bar(label, v.w, color))
			p.mu.Lock()
			offset := 0
			if active {
				offset = min(m.offset, max(0, len(m.frozen)-(v.h-1)))
			}
			for y := 0; y < v.h-1; y++ {
				if offset > 0 {
					put(v.x, v.y+1+y, m.frozen[len(m.frozen)-(v.h-1)-offset+y])
				} else {
					put(v.x, v.y+1+y, renderLine(p, y, v.w))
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
