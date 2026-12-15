package vt

import (
	"io"
	"unicode/utf8"
)

const (
	ground byte = iota
	escape
	designate
	csi
	discardCSI
	controlString
	stringEscape
)

type parser struct {
	state       byte
	charset     byte
	sequence    [256]byte
	length      int
	partial     [utf8.UTFMax]byte
	pending     int
	osc         bool
	stringTrail int
	last        rune
}

// Write accepts arbitrary PTY chunks. OSC/DCS/APC/PM/SOS are consumed in
// constant space; their contents are never returned to the host terminal.
func (e *Emulator) Write(b []byte) (int, error) {
	select {
	case <-e.done:
		return 0, io.ErrClosedPipe
	default:
	}
	n := len(b)
	for len(b) > 0 {
		if e.pending != 0 {
			if b[0]&0xc0 != 0x80 {
				e.pending = 0
				e.printRune(utf8.RuneError)
				continue // let escape and control bytes take effect
			}
			e.partial[e.pending] = b[0]
			e.pending++
			b = b[1:]
			if utf8.FullRune(e.partial[:e.pending]) {
				r, _ := utf8.DecodeRune(e.partial[:e.pending])
				e.pending = 0
				e.acceptRune(r)
			}
			continue
		}
		c := b[0]
		if e.state == ground {
			if c >= 32 && c < 127 {
				e.printASCII(c)
				b = b[1:]
				continue
			}
			if c >= utf8.RuneSelf {
				if !utf8.FullRune(b) {
					e.pending = copy(e.partial[:], b)
					break
				}
				r, size := utf8.DecodeRune(b)
				if r == utf8.RuneError && size == 1 && c >= 0x80 && c < 0xa0 {
					r = rune(c)
				}
				b = b[size:]
				e.acceptRune(r)
				continue
			}
		}
		e.consume(c)
		b = b[1:]
	}
	return n, nil
}
func (e *Emulator) acceptRune(r rune) {
	if r >= 0x80 && r < 0xa0 {
		switch r {
		case 0x84:
			e.index(false)
		case 0x85:
			e.index(false)
			e.X = 0
		case 0x8d:
			e.index(true)
		case 0x9b:
			e.state, e.length = csi, 0
		case 0x90, 0x98, 0x9d, 0x9e, 0x9f:
			e.startString(r == 0x9d)
		}
		return
	}
	e.printRune(r)
}
func (e *Emulator) startString(osc bool) {
	e.state, e.osc, e.stringTrail = controlString, osc, 0
}
func (e *Emulator) discardStringByte(c byte) {
	if e.stringTrail > 0 && c&0xc0 == 0x80 {
		e.stringTrail--
		return
	}
	e.stringTrail = 0
	switch {
	case c == 0x9c || c == 7 && e.osc || e.state == stringEscape && c == '\\':
		e.state = ground
	case c == 27:
		e.state = stringEscape
	default:
		e.state = controlString
		// 0x9c may occur as a continuation byte inside an OSC title.
		switch {
		case c >= 0xf0 && c <= 0xf4:
			e.stringTrail = 3
		case c >= 0xe0 && c <= 0xef:
			e.stringTrail = 2
		case c >= 0xc2 && c <= 0xdf:
			e.stringTrail = 1
		}
	}
}
func (e *Emulator) consume(c byte) {
	if e.state == controlString || e.state == stringEscape {
		e.discardStringByte(c)
		return
	}
	if c < 32 || c == 127 {
		switch c {
		case 8:
			e.X, e.wrap = max(0, e.X-1), false
		case 9:
			e.tab(false)
		case 10, 11, 12:
			e.index(false)
			if e.linefeed {
				e.X = 0
			}
		case 13:
			e.X, e.wrap = 0, false
		case 14:
			e.g1 = true
		case 15:
			e.g1 = false
		case 24, 26:
			e.state = ground
		case 27:
			e.state = escape
		}
		return
	}
	switch e.state {
	case escape:
		e.state = ground
		switch c {
		case '[':
			e.state, e.length = csi, 0
		case ']', 'P', 'X', '^', '_':
			e.startString(c == ']')
		case 'D':
			e.index(false)
		case 'E':
			e.X = 0
			e.index(false)
		case 'M':
			e.index(true)
		case 'H':
			e.tabs[e.X] = true
		case '7':
			e.saved = e.cursor
		case '8':
			e.cursor = e.saved
		case 'c':
			e.reset()
		case 'Z':
			e.reply("\x1b[?1;2c")
		default:
			if c >= 32 && c < 48 {
				e.state, e.charset = designate, c
			}
		}
	case designate:
		if e.charset == '(' || e.charset == ')' {
			e.graphics[e.charset-'('] = c == '0'
		}
		if c >= 48 {
			e.state = ground
		}
	case csi, discardCSI:
		if c >= 0x40 && c <= 0x7e {
			valid := e.state == csi
			e.state = ground
			if valid {
				e.command(c, e.sequence[:e.length])
			}
		} else if c < 32 || c >= 0x40 || e.length >= len(e.sequence) {
			e.state = discardCSI
		} else if e.state == csi {
			e.sequence[e.length] = c
			e.length++
		}
	}
}
func (e *Emulator) tab(back bool) {
	e.wrap = false
	if back {
		for e.X > 0 {
			e.X--
			if e.tabs[e.X] {
				break
			}
		}
	} else {
		for e.X < e.w-1 {
			e.X++
			if e.tabs[e.X] {
				break
			}
		}
	}
}
