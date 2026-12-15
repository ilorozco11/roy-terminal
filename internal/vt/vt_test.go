package vt

import (
	"io"
	"math"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func stream(t *testing.T, e *Emulator, text string) {
	t.Helper()
	for _, b := range []byte(text) {
		if n, err := e.Write([]byte{b}); n != 1 || err != nil {
			t.Fatalf("fragment: %d %v", n, err)
		}
	}
}
func line(e *Emulator, y int) string {
	var b strings.Builder
	for x := 0; x < e.Width(); {
		var c *Cell
		if y < 0 {
			c = e.ScrollbackCellAt(x, e.ScrollbackLen()+y)
		} else {
			c = e.CellAt(x, y)
		}
		if c == nil || c.Content == "" {
			b.WriteByte(' ')
			x++
		} else {
			b.WriteString(c.Content)
			x += max(1, c.Width)
		}
	}
	return strings.TrimRight(b.String(), " ")
}
func rows(t *testing.T, e *Emulator, expected ...string) {
	t.Helper()
	for y, want := range expected {
		if got := line(e, y); got != want {
			t.Fatalf("row %d: got %q, want %q", y, got, want)
		}
	}
}

func TestSplitUnicode(t *testing.T) {
	e := NewEmulator(24, 3)
	stream(t, e, "Ở Dĩ An\r\ne\u0302\u0301漢👩🏽‍💻🇻🇳❤️1️⃣!")
	rows(t, e, "Ở Dĩ An", "e\u0302\u0301漢👩🏽‍💻🇻🇳❤️1️⃣!")
	if e.X != 12 {
		t.Fatalf("cursor x=%d", e.X)
	}
	for _, i := range []int{1, 3, 5, 7, 9} {
		if e.CellAt(i, 1).Width != 2 || e.CellAt(i+1, 1).Width != 0 {
			t.Fatalf("bad double cell at %d", i)
		}
	}
	stream(t, e, "\x1b[2;3HX")
	rows(t, e, "Ở Dĩ An", "e\u0302\u0301 X👩🏽‍💻🇻🇳❤️1️⃣!")
	stream(t, e, "\x1b[H\x1b[2J"+strings.Repeat("x", 23)+"漢\u0301")
	rows(t, e, strings.Repeat("x", 23), "漢\u0301")
	e.Resize(1, 2)
	rows(t, e, "x", "")
}
func TestSGRCanonical(t *testing.T) {
	e := NewEmulator(20, 3)
	stream(t, e, "\x1b[1;4;38;5;216;48;2;9;10;11mA\x1b[22;24;39;49mB\x1b[38:2::12:34:56;107mC\x1b[mD")
	a, b, c, d := e.CellAt(0, 0).Style, e.CellAt(1, 0).Style, e.CellAt(2, 0).Style, e.CellAt(3, 0).Style
	if a.Diff(&b) != "\x1b[0;1;4;38;5;216;48;2;9;10;11m" || a.Diff(&a) != "" || !d.IsZero() || b.Diff(&a) != "\x1b[0m" || c.Diff(&b) != "\x1b[0;38;2;12;34;56;107m" {
		t.Fatalf("styles: %+v %+v %+v %+v", a, b, c, d)
	}
	stream(t, e, "\x1b[42m\x1b[K")
	if e.CellAt(19, 0).Style.bg != 3 {
		t.Fatal("erase lost background")
	}
}
func TestMovementEditAndDECLineDrawing(t *testing.T) {
	e := NewEmulator(12, 4)
	stream(t, e, "ABCDEF\x1b[3D\x1b[2@xy\x1b[1P\x1b[1X\x1b[2;1H\x1b(0lqqk\x1b(B\x1b7\x1b[1A\x1b[3GZ\x1b8!")
	rows(t, e, "ABZxy F", "┌──┐!")
	stream(t, e, "\x1b[2;3H\x1b[0J")
	rows(t, e, "ABZxy F", "┌─")
	stream(t, e, "\x1b[2;2H\x1b[1J\x1b[3;1Habc\r\x1b[4h!\x1b[4l\x1b[4;1Hxyz")
	rows(t, e, "", "", "!abc", "xyz")
	stream(t, e, "\x1b[3;1H\x1b[L")
	rows(t, e, "", "", "", "!abc")
	stream(t, e, "\x1b[M")
	rows(t, e, "", "", "!abc", "")
}
func TestScrollRegionAndAlt(t *testing.T) {
	e := NewEmulator(8, 4)
	e.SetScrollbackSize(2)
	stream(t, e, "one\r\ntwo\r\nthree\r\nfour\r\nfive\r\nsix\r\nseven")
	rows(t, e, "four", "five", "six", "seven")
	if e.ScrollbackLen() != 2 || line(e, -2) != "two" || line(e, -1) != "three" {
		t.Fatal("history ring out of order")
	}
	stream(t, e, "\x1b[?25l\x1b[?1h\x1b[?2004h\x1b[?1049h")
	if !e.CursorHidden() || !e.ApplicationCursor() || !e.BracketedPaste() || e.ScrollbackLen() != 0 {
		t.Fatal("modes not applied")
	}
	stream(t, e, "head\r\nmiddle\r\nnext\r\nfoot\x1b[2;3r\x1b[?6h\x1b[2;1H\nnew")
	rows(t, e, "head", "next", "new", "foot")
	stream(t, e, "\x1b[H\x1bM")
	rows(t, e, "head", "", "next", "foot")
	stream(t, e, "\x1b[?6l\x1b[?1049l\x1b[?1;25;2004l\x1b[?25h!")
	rows(t, e, "four", "five", "six", "seven!")
	if e.CursorHidden() || e.ApplicationCursor() || e.BracketedPaste() || e.ScrollbackLen() != 2 {
		t.Fatal("restore")
	}
	stream(t, e, "\x1b[?1049h")
	rows(t, e, "", "", "", "")
	stream(t, e, "\x1b[?1049l\x1b[3J")
	if e.ScrollbackLen() != 0 {
		t.Fatal("ED3 did not erase history")
	}
}
func TestCursorReportsAndClose(t *testing.T) {
	e := NewEmulator(10, 3)
	stream(t, e, "\x1b[2;4H\x1b[6n\x1b[?6n\x1b[5n\x1b[c\x1b[>c\x1b[18t")
	want := "\x1b[2;4R\x1b[?2;4R\x1b[0n\x1b[?1;2c\x1b[>0;0;0c\x1b[8;3;10t"
	var result strings.Builder
	done := make(chan error, 1)
	go func() {
		var buf [2]byte
		for {
			n, err := e.Read(buf[:])
			if err != nil {
				done <- err
				return
			}
			result.Write(buf[:n])
			if result.Len() >= len(want) {
				done <- nil
				return
			}
		}
	}()
	select {
	case err := <-done:
		if err != nil || result.String() != want {
			t.Fatalf("reply=%q err=%v", result.String(), err)
		}
	case <-time.After(time.Second):
		e.Close()
		t.Fatal("reply blocked")
	}
	go func() { _, err := e.Read(make([]byte, 8)); done <- err }()
	_ = e.Close()
	_ = e.Close()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock Read")
	}
	if _, err := e.Write([]byte("ignored")); err != io.ErrClosedPipe {
		t.Fatal(err)
	}
}
func TestControlStringsAndBounds(t *testing.T) {
	e := NewEmulator(math.MaxInt, math.MaxInt)
	if e.Width() != maxWidth || e.Height() != maxHeight {
		t.Fatal("dimension cap")
	}
	e.Resize(9, 2)
	e.SetScrollbackSize(math.MaxInt)
	if e.limit != maxHistory {
		t.Fatal("history cap")
	}
	stream(t, e, "A\x1b]52;c;INVISIBLE\x07B\x1b]0;ÜINVISIBLE\x1b\\C\x1bPdata\x07INVISIBLE\x1b\\D\x1b_hidden\x1b\\E\x1b[?9999999999hF")
	rows(t, e, "ABCDEF")
	stream(t, e, "\x1b]8;;"+strings.Repeat("x", 1<<16)+"\x1b\\G\x1b["+strings.Repeat("9", 500)+"mH\x1b["+strings.Repeat("1;", 128)+"mI")
	rows(t, e, "ABCDEFGHI")
	if !e.style.IsZero() || len(e.replies) > 0 {
		t.Fatal("malformed data changed state")
	}
	stream(t, e, "\r\nX"+strings.Repeat("\u0301", 1<<12))
	if s := line(e, 1); len(s) > maxClusterBytes || !utf8.ValidString(s) {
		t.Fatal("unbounded combining cluster")
	}
	stream(t, e, strings.Repeat("\x1b[6n", 4096))
	if len(e.replies) != cap(e.replies) {
		t.Fatal("query backpressure")
	}
}

func FuzzFragmentedVT(f *testing.F) {
	for _, s := range []string{"\x1b[?1049h漢\r\n🐈\x1b[M\x1b[?1049l", "\x1b[3;4r\x1b[?6h\x1b[999;999H\x1b[999X\x1b[999L", "\xc3\x1b[2J\x1b]52;;x", "🌸🌸\x1b[4h\x1b[3D\x1b[P\x1b[5@", "\x1b[38:2::255:255:0mĐ"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			t.Skip()
		}
		e := NewEmulator(9, 4)
		e.SetScrollbackSize(3)
		for i, b := range data {
			if i%31 == 30 {
				e.Resize(int(b%23)+1, int(b%7)+1)
			}
			e.Write(data[i : i+1])
			if e.X < 0 || e.Y < 0 || e.X >= e.w || e.Y >= e.h || len(e.history) > 3 || e.top < 0 || e.bottom >= e.h || e.top > e.bottom {
				t.Fatalf("bounds at %d", i)
			}
		}
		for _, row := range e.rows {
			for x, c := range row {
				if !utf8.ValidString(c.Content) || len(c.Content) > maxClusterBytes || strings.IndexFunc(c.Content, unicode.IsControl) >= 0 {
					t.Fatalf("unsafe cell %q", c.Content)
				}
				if c.Width == 2 && (x >= e.w-1 || row[x+1].Width != 0) {
					t.Fatalf("bad wide cell %d", x)
				}
			}
		}
	})
}

func BenchmarkTUIOutput(b *testing.B) {
	e := NewEmulator(120, 35)
	e.SetScrollbackSize(300)
	frame := []byte(strings.Repeat("\x1b[2K\r\x1b[1;32m✓ completed\x1b[0m  Tiếng Việt 👩‍💻 · 20 files  \x1b[38;5;117m12ms\x1b[0m\r\n", 64))
	b.SetBytes(int64(len(frame)))
	b.ReportAllocs()
	for b.Loop() {
		e.Write(frame)
	}
}

func TestPlainLabelFit(t *testing.T) {
	for _, v := range []struct {
		text string
		w    int
		want string
	}{
		{"Dĩ An", 8, "Dĩ An   "}, {"abc漢!", 4, "abc "}, {"a👩‍💻z", 3, "a👩‍💻"},
		{"àe\u0302\u0301z", 2, "àe\u0302\u0301"}, {"🇻🇳z", 2, "🇻🇳"}, {"ok\x1b[0m\n", 8, "ok?[0m? "},
		{"abc", 0, ""}, {"a\u202eb", 2, "ab"},
	} {
		if got := Fit(v.text, v.w); got != v.want {
			t.Fatalf("Fit(%q,%d) = %q, want %q", v.text, v.w, got, v.want)
		}
	}
}

func TestClippedRowLifetime(t *testing.T) {
	e := NewEmulator(14, 3)
	e.SetScrollbackSize(2)
	stream(t, e, "abc漢xyz\r\nsaved-tail")
	e.Resize(4, 3)
	rows(t, e, "abc", "save")
	stream(t, e, "\r\x1b[2Knew\r\nhere\r\nlast")
	e.Resize(14, 3)
	rows(t, e, "new", "here", "last")
	if got := line(e, -1); got != "abc漢xyz" {
		t.Fatalf("clipped history: %q", got)
	}
	stream(t, e, "\x1b[Habc漢xyz")
	e.Resize(4, 3)
	stream(t, e, "\x1b[1;4HX")
	e.Resize(14, 3)
	rows(t, e, "abcX")
	e.Resize(2, 3)
	stream(t, e, "\x1bc")
	e.Resize(14, 3)
	rows(t, e, "", "", "")
}

func TestClippedSavedCursorAndPendingWrap(t *testing.T) {
	e := NewEmulator(5, 3)
	stream(t, e, "12345\x1b7\r\n")
	e.Resize(2, 3)
	e.Resize(4, 3)
	e.Resize(9, 3)
	stream(t, e, "\x1b8!")
	rows(t, e, "12345!")
	e.Resize(6, 3)
	stream(t, e, "x")
	rows(t, e, "12345!", "x")
	e.Resize(1, 3)
	e.Resize(6, 3)
	stream(t, e, "y")
	rows(t, e, "12345!", "xy")
}

func TestClusterPromotionAtRightMargin(t *testing.T) {
	for _, glyph := range []string{"🇻🇳", "❤️", "1️⃣"} {
		e := NewEmulator(2, 2)
		stream(t, e, "a"+glyph)
		rows(t, e, "a", glyph)
		if e.CellAt(0, 1).Width != 2 || e.CellAt(1, 1).Width != 0 {
			t.Fatalf("split glyph %q", glyph)
		}
	}
}

func TestClippedControlOnlyAndScreenIsolation(t *testing.T) {
	const main = "Đe\u0302\u0301漢Việt"
	e := NewEmulator(20, 3)
	stream(t, e, main)
	e.Resize(3, 3) // clip the wide character, plus the remaining accented text
	rows(t, e, "Đe\u0302\u0301")
	stream(t, e, "\x1b[32m\x1b[0m\x1b[6n") // stream() splits each byte
	if len(e.replies) != 1 {
		t.Fatalf("expected one cursor reply, got %d", len(e.replies))
	}
	if got := <-e.replies; string(got) != "\x1b[1;3R" {
		t.Fatalf("visible cursor query: %q", got)
	}
	e.Resize(20, 3)
	stream(t, e, "!")
	rows(t, e, main+"!")
	if e.X != 9 {
		t.Fatalf("restored cursor = %d", e.X)
	}
	stream(t, e, "\x1b[?1049hother-editor")
	e.Resize(3, 3)
	stream(t, e, "\x1b[?1049l\x1b[?1049hnew")
	e.Resize(20, 3)
	rows(t, e, "new")
	stream(t, e, "\x1b[?1049l?")
	rows(t, e, main+"!?")
	e.Resize(3, 3)
	stream(t, e, "\r\x1b[2Kok")
	e.Resize(20, 3)
	rows(t, e, "ok")
}
