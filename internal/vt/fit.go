package vt

import (
	"strings"
	"unicode"
)

// Fit returns one plain, control-free label truncated and space-padded to
// width terminal columns (capped to Roy's maximum). Never executes VT input.
func Fit(text string, width int) string {
	width = min(maxWidth, width)
	if width <= 0 {
		return ""
	}
	var s screen
	row := make([]Cell, width)
	s.rows = [][]Cell{row}
	e := Emulator{screen: &s, w: width, h: 1, nowrap: true}
	for _, r := range text {
		if unicode.IsControl(r) {
			r = '?'
		}
		if e.wrapX != 0 && !clusterMark(r) && !e.joining() {
			break
		}
		if wide(r) && !clusterMark(r) && e.X+2 > width && !e.joining() {
			break
		}
		e.printRune(r)
	}
	var out strings.Builder
	out.Grow(width)
	for x := 0; x < width; {
		c := row[x]
		if c.Content != "" {
			out.WriteString(c.Content)
		} else {
			out.WriteByte(' ')
		}
		x += max(1, c.Width)
	}
	return out.String()
}
func (e *Emulator) joining() bool {
	x := e.X - 1
	if e.wrapX != 0 {
		x++
	}
	if x > 0 && e.rows[e.Y][x-1].Width == 2 {
		x--
	}
	return x >= 0 && strings.HasSuffix(e.rows[e.Y][x].Content, "\u200d")
}
