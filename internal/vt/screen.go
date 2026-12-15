// Package vt is Roy's small, source-owned terminal screen for CLI panes.
// A pane serializes writes, resize and rendering under its existing mutex.
// A single reply reader and Close may run concurrently with the writer.
package vt

import (
	"io"
	"sync"
)

// Keep a hard upper bound even if an IPC client supplies bogus dimensions.
const maxWidth, maxHeight, maxHistory = 360, 120, 300

type Cell struct {
	Content string
	Width   int
	Style   Style
}

var EmptyCell = Cell{Width: 1}

type Point struct{ X, Y int }
type cursor struct {
	Point
	style Style
	wrapX int // logical insertion column when at or beyond the right edge; 0 otherwise
}
type screen struct {
	cursor
	saved       cursor
	rows        [][]Cell
	top, bottom int // inclusive
}
type Emulator struct {
	*screen
	primary, alternate                                         *screen
	w, h                                                       int
	history                                                    [][]Cell
	first, limit                                               int
	hidden, paste, appCursor, origin, nowrap, insert, linefeed bool
	graphics                                                   [2]bool
	g1                                                         bool
	tabs                                                       [maxWidth]bool
	parser
	glyphs  *glyphCache
	replies chan string
	tail    string
	done    chan struct{}
	once    sync.Once
}

func NewEmulator(w, h int) *Emulator {
	e := &Emulator{glyphs: &glyphCache{}, replies: make(chan string, 64), done: make(chan struct{})}
	e.w, e.h = dimensions(w, h)
	e.reset()
	return e
}
func dimensions(w, h int) (int, int) { return min(max(1, w), maxWidth), min(max(1, h), maxHeight) }
func (e *Emulator) reset() {
	e.parser = parser{}
	if e.primary == nil {
		e.primary = e.newScreen()
	} else {
		e.resetScreen(e.primary)
	}
	if e.alternate != nil {
		e.resetScreen(e.alternate)
	}
	e.screen = e.primary
	e.history, e.first = nil, 0
	e.hidden, e.paste, e.appCursor, e.origin, e.nowrap, e.insert, e.linefeed = false, false, false, false, false, false, false
	e.graphics, e.g1 = [2]bool{}, false
	for i := range e.tabs {
		e.tabs[i] = i%8 == 0
	}
}
func (e *Emulator) resetScreen(s *screen) {
	rows := s.rows
	for i, row := range rows {
		clear(row[:cap(row)])
		rows[i] = row[:e.w:e.w]
	}
	*s = screen{rows: rows, bottom: e.h - 1}
}
func (e *Emulator) newScreen() *screen {
	s := &screen{rows: make([][]Cell, e.h), bottom: e.h - 1}
	for i := range s.rows {
		s.rows[i] = make([]Cell, e.w)
	}
	return s
}
func (e *Emulator) IsAltScreen() bool       { return e.screen != e.primary }
func (e *Emulator) Width() int              { return e.w }
func (e *Emulator) Height() int             { return e.h }
func (e *Emulator) CursorPosition() Point   { return e.Point }
func (e *Emulator) CursorHidden() bool      { return e.hidden }
func (e *Emulator) BracketedPaste() bool    { return e.paste }
func (e *Emulator) ApplicationCursor() bool { return e.appCursor }
func cell(row []Cell, x int) *Cell {
	if x < 0 || x >= len(row) {
		return nil
	}
	return &row[x]
}
func (e *Emulator) CellAt(x, y int) *Cell {
	if y < 0 || y >= e.h {
		return nil
	}
	row := e.rows[y]
	if x == len(row) && x < e.w {
		// The right edge cuts a wide glyph; do not render half of it.
		return &Cell{}
	}
	return cell(row, x)
}
func (e *Emulator) ScrollbackCellAt(x, y int) *Cell {
	if y < 0 || y >= e.ScrollbackLen() {
		return nil
	}
	return cell(e.history[(e.first+y)%len(e.history)], x)
}
func (e *Emulator) ScrollbackLen() int {
	if e.screen != e.primary {
		return 0
	}
	return len(e.history)
}
func (e *Emulator) SetScrollbackSize(n int) {
	n = max(0, min(n, maxHistory))
	if n == e.limit {
		return
	}
	old := e.history
	e.history = make([][]Cell, 0, n)
	for i := max(0, len(old)-n); i < len(old); i++ {
		e.history = append(e.history, old[(e.first+i)%len(old)])
	}
	e.first, e.limit = 0, n
}

// Save a full row in a ring and hand back the evicted allocation, if any.
func (e *Emulator) remember(row []Cell) []Cell {
	row = row[:cap(row)] // preserve clipped columns when the row scrolls out
	if e.limit == 0 {
		return row
	}
	if len(e.history) < e.limit {
		e.history = append(e.history, row)
		return nil
	}
	spare := e.history[e.first]
	e.history[e.first] = row
	e.first = (e.first + 1) % e.limit
	return spare
}

// A row's capacity keeps its full contents across horizontal resizes, bounded
// by maxWidth. Its length is the visible prefix, excluding any half glyph at
// the right edge. Rows scroll with their own tails, even on the inactive screen.
// This is not paragraph reflow: a child edit takes ownership of that row.
func resizeRow(row []Cell, w int) []Cell {
	whole := row[:cap(row)]
	if len(whole) < w {
		out := make([]Cell, w)
		copy(out, whole)
		return out
	}
	if whole[w-1].Width == 2 {
		return whole[:w-1]
	}
	return whole[:w]
}

// Any edit invalidates only this row's clipped tail. Drop references to
// clipped glyphs and make the rightmost column writable even after a cut.
func (e *Emulator) editRow(y int) []Cell {
	row := e.rows[y]
	if len(row) != cap(row) {
		clear(row[len(row):cap(row)])
		row = row[:e.w:e.w]
		e.rows[y] = row
	}
	return row
}

func (e *Emulator) Resize(w, h int) {
	w, h = dimensions(w, h)
	if w == e.w && h == e.h {
		return
	}
	for _, s := range []*screen{e.primary, e.alternate} {
		if s == nil {
			continue
		}
		// Keep the cursor visible when shrinking. No speculative line reflow.
		drop := max(0, s.Y-h+1)
		if s == e.primary {
			for _, r := range s.rows[:drop] {
				e.remember(r)
			}
		}
		rows := make([][]Cell, h)
		for i := range rows {
			if i+drop < len(s.rows) {
				rows[i] = resizeRow(s.rows[i+drop], w)
			} else {
				rows[i] = make([]Cell, w)
			}
		}
		for _, c := range []*cursor{&s.cursor, &s.saved} {
			x := max(c.X, c.wrapX)
			c.X, c.Y = min(x, w-1), clamp(c.Y-drop, 0, h-1)
			c.wrapX = 0
			if x >= w {
				c.wrapX = x
			}
		}
		s.rows, s.top, s.bottom = rows, 0, h-1
	}
	e.w, e.h = w, h
}

// erase clears portions of a row, including the other half of a split glyph.
// Zero-value cells denote plain blanks (or a continuation after a wide cell).
func (e *Emulator) erase(row []Cell, lo, hi int) {
	if lo >= hi {
		return
	}
	if lo > 0 && row[lo-1].Width == 2 {
		lo--
	}
	if hi < e.w && row[hi-1].Width == 2 {
		hi++
	}
	if e.style.bg == 0 {
		clear(row[lo:hi])
	} else {
		for i := lo; i < hi; i++ {
			row[i] = Cell{Width: 1, Style: Style{bg: e.style.bg}}
		}
	}
}
func (e *Emulator) scroll(top, bottom, n int, up, history bool) {
	for range min(n, bottom-top+1) {
		var spare []Cell
		if up {
			spare = e.rows[top]
			if history && top == 0 && bottom == e.h-1 && e.screen == e.primary {
				spare = e.remember(spare)
			}
			copy(e.rows[top:bottom], e.rows[top+1:bottom+1])
		} else {
			spare = e.rows[bottom]
			copy(e.rows[top+1:bottom+1], e.rows[top:bottom])
		}
		if cap(spare) != e.w {
			spare = make([]Cell, e.w)
		}
		e.erase(spare, 0, e.w)
		if up {
			e.rows[bottom] = spare
		} else {
			e.rows[top] = spare
		}
	}
}
func (e *Emulator) index(reverse bool) {
	e.wrapX = 0
	if reverse {
		if e.Y == e.top {
			e.scroll(e.top, e.bottom, 1, false, false)
		} else {
			e.Y = max(e.Y-1, 0)
		}
	} else {
		if e.Y == e.bottom {
			e.scroll(e.top, e.bottom, 1, true, true)
		} else {
			e.Y = min(e.Y+1, e.h-1)
		}
	}
}
func (e *Emulator) shift(n int, insert bool) {
	row, x := e.editRow(e.Y), e.X
	n = min(n, e.w-x)
	if x > 0 && row[x-1].Width == 2 {
		row[x-1] = Cell{}
	}
	if insert {
		copy(row[x+n:], row[x:e.w-n])
		clear(row[x : x+n])
		e.erase(row, x, x+n)
		if row[e.w-1].Width == 2 {
			row[e.w-1] = Cell{}
		}
	} else {
		copy(row[x:], row[x+n:])
		clear(row[e.w-n:])
		e.erase(row, e.w-n, e.w)
	}
}

// Never block a PTY output writer on a slow or disconnected reader. Replies
// are synthetic strings only, never untrusted escape-sequence payloads.
func (e *Emulator) reply(s string) {
	select {
	case e.replies <- s:
	default:
	}
}
func (e *Emulator) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	if e.tail == "" {
		select {
		case <-e.done:
			return 0, io.EOF
		case e.tail = <-e.replies:
		}
	}
	n := copy(b, e.tail)
	e.tail = e.tail[n:]
	return n, nil
}
func (e *Emulator) Close() error { e.once.Do(func() { close(e.done) }); return nil }
