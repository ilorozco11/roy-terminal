package vt

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Terminal-cell heuristic, not a complete UAX #29 implementation. Locale-
// ambiguous symbols are narrow. Width promotion handles common emoji sequences.
const maxClusterBytes = 96

func regional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }
func wide(r rune) bool {
	return r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f ||
		r >= 0xac00 && r <= 0xd7a3 || r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe10 && r <= 0xfe19 || r >= 0xfe30 && r <= 0xfe6f ||
		r >= 0xff01 && r <= 0xff60 || r >= 0xffe0 && r <= 0xffe6 ||
		r >= 0x1b000 && r <= 0x1b2ff || r >= 0x1f200 && r <= 0x1faff ||
		r >= 0x20000 && r <= 0x3fffd ||
		r >= 0x231a && r <= 0x231b || r >= 0x23e9 && r <= 0x23ec || r == 0x23f0 || r == 0x23f3 ||
		r == 0x2614 || r == 0x2615 || r >= 0x2648 && r <= 0x2653 || r == 0x267f || r == 0x2693 ||
		r == 0x26a1 || r == 0x26aa || r == 0x26ab || r == 0x26bd || r == 0x26be || r == 0x26c4 ||
		r == 0x26c5 || r == 0x26ce || r == 0x26d4 || r == 0x26ea || r == 0x26f2 || r == 0x26f3 ||
		r == 0x26f5 || r == 0x26fa || r == 0x26fd || r == 0x2705 || r == 0x270a || r == 0x270b ||
		r == 0x2728 || r == 0x274c || r == 0x274e || r >= 0x2753 && r <= 0x2755 || r == 0x2757 ||
		r >= 0x2795 && r <= 0x2797 || r == 0x27b0 || r == 0x27bf || r == 0x2b1b || r == 0x2b1c ||
		r == 0x2b50 || r == 0x2b55)
}

var lineDrawing = []rune("◆▒␉␌␍␊°±␤␋┘┐┌└┼⎺⎻─⎼⎽├┤┴┬│≤≥π≠£·")

func (e *Emulator) printASCII(c byte) {
	if c >= 96 && (!e.g1 && e.graphics[0] || e.g1 && e.graphics[1]) {
		e.put(lineDrawing[c-96], 1)
	} else {
		e.put(rune(c), 1)
	}
}
func clusterMark(r rune) bool {
	return unicode.Is(unicode.M, r) || r == 0x200d || r >= 0x1f3fb && r <= 0x1f3ff || r >= 0xe0020 && r <= 0xe007f
}
func (e *Emulator) printRune(r rune) {
	mark := clusterMark(r)
	if !mark && unicode.Is(unicode.Cf, r) {
		return
	}
	x := e.X - 1
	if e.wrapX != 0 {
		x = e.wrapX - 1
	}
	if x >= 0 && x < len(e.rows[e.Y]) {
		row := e.rows[e.Y]
		if x > 0 && row[x-1].Width == 2 {
			x--
		}
		prev := &row[x]
		flag := regional(r) && len(prev.Content) == 4 && regional(firstRune(prev.Content))
		joined := strings.HasSuffix(prev.Content, "\u200d") && r >= 0x2300
		if mark || joined || flag {
			if prev.Content == "" || len(prev.Content)+utf8.RuneLen(r) > maxClusterBytes {
				return
			}
			row = e.editRow(e.Y)
			prev = &row[x]
			if prev.Width == 1 && (r == 0xfe0f || r == 0x20e3 || flag || joined && wide(r)) {
				if x+1 >= e.w {
					// A split flag/keycap may become wide only after its first
					// rune reached the margin. Move it intact, like a wide rune.
					if e.nowrap || e.w < 2 {
						return
					}
					glyph := Cell{Width: 2, Style: prev.Style, Content: e.glyph(prev.Content, r)}
					e.erase(row, x, x+1)
					e.X = 0
					e.index(false)
					if e.insert {
						e.shift(2, true)
					}
					row = e.editRow(e.Y)
					e.erase(row, 0, 2)
					row[0], row[1] = glyph, Cell{}
					e.advance(2)
					return
				}
				e.erase(row, x+1, x+2)
				row[x+1] = Cell{}
				prev.Width = 2
				e.advance(x + 2)
			}
			prev.Content = e.glyph(prev.Content, r)
			return
		}
	}
	if !mark {
		if wide(r) {
			e.put(r, 2)
		} else {
			e.put(r, 1)
		}
	}
}
func firstRune(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }
func (e *Emulator) advance(x int) {
	e.X, e.wrapX = min(x, e.w-1), 0
	if x >= e.w {
		e.wrapX = x
	}
}
func (e *Emulator) put(r rune, width int) {
	if width > e.w {
		return
	}
	if e.wrapX != 0 || e.X+width > e.w {
		if !e.nowrap {
			e.X = 0
			e.index(false)
		} else if e.X+width > e.w {
			return
		}
	}
	if e.insert {
		e.shift(width, true)
	}
	row, x := e.editRow(e.Y), e.X
	if x > 0 && row[x-1].Width == 2 {
		row[x-1] = Cell{}
	}
	if width == 2 {
		if row[x+1].Width == 2 {
			row[x+2] = Cell{}
		}
		row[x+1] = Cell{}
	}
	row[x] = Cell{Content: e.glyph("", r), Width: width, Style: e.style}
	e.last = r
	e.advance(x + width)
}

// Avoid a separate heap string per ASCII cell, or a map whose size grows
// with the stream. Each pane retains at most 128 recent non-ASCII glyphs.
var ascii = func() (table [128]string) {
	for i := range table {
		table[i] = string(rune(i))
	}
	return table
}()

type glyphCache [128]struct {
	prefix, text string
	r            rune
}

func (e *Emulator) glyph(prefix string, r rune) string {
	if prefix == "" && r < utf8.RuneSelf {
		return ascii[r]
	}
	if e.glyphs == nil {
		return prefix + string(r)
	}
	slot := &e.glyphs[(int(r)+31*len(prefix))%len(e.glyphs)]
	if slot.r != r || slot.prefix != prefix {
		slot.r, slot.prefix, slot.text = r, prefix, prefix+string(r)
	}
	return slot.text
}
