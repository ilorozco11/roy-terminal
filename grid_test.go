package main

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestHorizontalSplitPreservesQuietRows(t *testing.T) {
	m, _, p := regressionMux(t)
	m.resize(239, 34)
	text := strings.Repeat("X", 58) + "漢 Tiếng Việt 🌱 END"
	p.emu.Write([]byte(text + "\r\n"))
	for _, w := range []int{119, 85, 119, 239} {
		m.resize(w, 34)
	}
	if got := strings.TrimRight(renderLine(p, 0, 119), " "); got != text {
		t.Fatalf("line after splits: %q", got)
	}
	m.resize(119, 34)
	p.pt.(*regressionStream).r = strings.NewReader("\x1b[2J\x1b[Hnew")
	p.readOutput()
	m.resize(239, 34)
	if got := strings.TrimRight(renderLine(p, 0, 119), " "); got != "new" {
		t.Fatalf("stale line: %q", got)
	}
}
func TestScrollHoldsDuringLiveOutput(t *testing.T) {
	m, _, p := regressionMux(t)
	write := func(s string) { p.pt.(*regressionStream).r = strings.NewReader(s); p.readOutput() }
	write(strings.Repeat("history\r\n", 100))
	m.hotkey('[')
	if !strings.Contains(m.render(), "history") {
		t.Fatal("missing history")
	}
	write(strings.Repeat("live\r\n", 350))
	if strings.Contains(m.render(), "live") {
		t.Fatal("frozen viewport moved")
	}
	m.hotkey(']')
	if !strings.Contains(m.render(), "live") || m.frozen != nil {
		t.Fatal("did not return to live")
	}
}

func TestSplitCursorAndOutput(t *testing.T) {
	for _, mode := range []string{"quiet", "status", "alternate"} {
		t.Run(mode, func(t *testing.T) {
			m, _, p := regressionMux(t)
			m.resize(239, 34) // pane width 119
			write := func(s string) { p.pt.(*regressionStream).r = strings.NewReader(s); p.readOutput() }
			text := strings.Repeat("a", 65) + "SAVED-END"
			write(text)
			if mode == "alternate" {
				write("\x1b[?1049hEDITOR")
			}
			m.resize(85, 34) // pane width 42
			if mode == "status" {
				write("\r\nstatus")
			}
			m.resize(239, 34)
			if mode == "alternate" {
				write("\x1b[?1049l")
			}
			write("!")
			want, x := text+"!", len(text)+1
			if mode == "status" {
				want, x = text, len("status!")
				if got := strings.TrimSpace(renderLine(p, 1, 119)); got != "status!" {
					t.Fatalf("new row %q", got)
				}
			}
			if got := strings.TrimSpace(renderLine(p, 0, 119)); got != want || p.emu.CursorPosition().X != x {
				t.Fatalf("after resize: row=%q cursor=%+v", got, p.emu.CursorPosition())
			}
		})
	}
}

func TestShortPaneScrollCoverage(t *testing.T) {
	m, _, p := regressionMux(t)
	m.current().root.side = false
	m.current().root.ratio = 75
	m.resize(119, 34)
	if p.emu.Height() != 7 {
		t.Fatal("expected 7-line pane")
	}
	var input strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&input, "L%03d\r\n", i)
	}
	p.pt.(*regressionStream).r = strings.NewReader(input.String())
	p.readOutput()
	for _, key := range []byte{'[', ']'} {
		var frames strings.Builder
		for steps := 0; ; steps++ {
			frames.WriteString(m.render())
			if key == '[' && m.offset == p.emu.ScrollbackLen() || key == ']' && m.offset == 0 {
				break
			}
			if steps >= 100 {
				t.Fatal("scroll did not reach end")
			}
			m.hotkey(key)
		}
		for i := 1; i <= 100; i++ {
			if !strings.Contains(frames.String(), fmt.Sprintf("L%03d", i)) {
				t.Fatalf("%c skipped line %d", key, i)
			}
		}
		// The next traversal starts at the same visible boundary.
		m.screen = nil
	}
}

type resizeFailure struct {
	*regressionStream
	fail bool
}

func (f *resizeFailure) Resize(w, h int) error {
	f.resizes++
	if f.fail {
		return io.ErrShortWrite
	}
	f.width, f.height = w, h
	return nil
}

func TestResizeRetryIsBounded(t *testing.T) {
	m, _, p := regressionMux(t)
	pt := &resizeFailure{&regressionStream{}, true}
	p.pt = pt
	m.resize(119, 34)
	if !p.resizePending || pt.resizes != 2 || !strings.Contains(m.note, "resize failed") {
		t.Fatalf("failure attempts=%d note=%q", pt.resizes, m.note)
	}
	pt.fail = false
	m.resize(119, 34)
	m.resize(119, 34)
	if p.resizePending || pt.resizes != 3 || pt.width != p.emu.Width() || pt.height != p.emu.Height() || m.note != "" {
		t.Fatalf("retry attempts=%d note=%q", pt.resizes, m.note)
	}
}
