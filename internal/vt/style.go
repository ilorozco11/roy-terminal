package vt

import (
	"strconv"
	"strings"
)

type color uint32 // 0: default, 1..256: palette, 1<<24 | RRGGBB: RGB
const rgb color = 1 << 24

type Style struct {
	fg, bg color
	attrs  uint16
}

func (s Style) Equal(other *Style) bool { return s == *other }
func (s Style) IsZero() bool            { return s == Style{} }

// Diff emits only canonical numeric SGR constructed from state, not raw PTY data.
// Resetting before changing style avoids inherited attributes on split borders.
func (s Style) Diff(old *Style) string {
	if s == *old {
		return ""
	}
	var b strings.Builder
	b.WriteString("\x1b[0")
	add := func(n int) { b.WriteByte(';'); b.WriteString(strconv.Itoa(n)) }
	for i := 1; i <= 9; i++ {
		if s.attrs&(1<<i) != 0 {
			add(i)
		}
	}
	emit := func(c color, start int) {
		switch {
		case c == 0:
		case c&rgb != 0:
			add(start + 8)
			add(2)
			add(int(c >> 16 & 255))
			add(int(c >> 8 & 255))
			add(int(c & 255))
		case c <= 8:
			add(start + int(c) - 1)
		case c <= 16:
			add(start + 60 + int(c) - 9)
		default:
			add(start + 8)
			add(5)
			add(int(c) - 1)
		}
	}
	emit(s.fg, 30)
	emit(s.bg, 40)
	b.WriteByte('m')
	return b.String()
}

// Support both semicolon and colon colors, including 38:2::R:G:B. Bound
// parameters so malformed streams cannot force unbounded work per command.
func (s *Style) sgr(seq []byte) {
	var p [64]int
	var colon [64]bool
	last := 0
	for _, b := range seq {
		switch {
		case b == ';' || b == ':':
			last++
			if last >= len(p) {
				return
			}
			colon[last] = b == ':'
		case b >= '0' && b <= '9':
			p[last] = min(65535, p[last]*10+int(b-'0'))
		default:
			return
		}
	}
	for i := 0; i <= last; i++ {
		code := p[i]
		switch {
		case code == 0:
			*s = Style{}
		case code >= 1 && code <= 9:
			if code == 4 && i < last && colon[i+1] {
				i++
				if p[i] == 0 {
					s.attrs &^= 1 << 4
					continue
				}
			}
			s.attrs |= 1 << code
		case code == 21:
			s.attrs |= 1 << 4
		case code == 22:
			s.attrs &^= 1<<1 | 1<<2
		case code == 25:
			s.attrs &^= 1<<5 | 1<<6
		case code >= 23 && code <= 29:
			s.attrs &^= 1 << (code - 20)
		case code >= 30 && code <= 37:
			s.fg = color(code - 29)
		case code == 39:
			s.fg = 0
		case code >= 40 && code <= 47:
			s.bg = color(code - 39)
		case code == 49:
			s.bg = 0
		case code >= 90 && code <= 97:
			s.fg = color(code - 81)
		case code >= 100 && code <= 107:
			s.bg = color(code - 91)
		case code == 38 || code == 48 || code == 58:
			if i >= last {
				return
			}
			i++
			var c color
			switch p[i] {
			case 5:
				if i >= last {
					return
				}
				i++
				if p[i] > 255 {
					continue
				}
				c = color(p[i] + 1)
			case 2:
				if i+4 <= last && colon[i+4] {
					i++
				}
				if i+3 > last {
					return
				}
				i += 3
				r, g, b := p[i-2], p[i-1], p[i]
				if r > 255 || g > 255 || b > 255 {
					continue
				}
				c = rgb | color(r<<16|g<<8|b)
			default:
				return
			}
			if code == 38 {
				s.fg = c
			} else if code == 48 {
				s.bg = c
			}
		}
	}
}
