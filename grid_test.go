package main

import (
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
