package vt

import "strconv"

func clamp(v, lo, hi int) int { return min(max(lo, v), hi) }
func (e *Emulator) home() {
	e.X, e.Y, e.wrapX = 0, 0, 0
	if e.origin {
		e.Y = e.top
	}
}
func (e *Emulator) moveY(delta int) {
	lo, hi := 0, e.h-1
	if e.Y >= e.top && e.Y <= e.bottom {
		lo, hi = e.top, e.bottom
	}
	e.Y = clamp(e.Y+delta, lo, hi)
}

func (e *Emulator) command(final byte, seq []byte) {
	var prefix byte
	if len(seq) > 0 && seq[0] >= 60 && seq[0] <= 63 {
		prefix = seq[0]
		seq = seq[1:]
	}
	if final == 'm' && prefix == 0 {
		e.style.sgr(seq)
		return
	}
	// Ignore unsupported intermediate bytes (e.g. DECSCUSR, DECSTR).
	var params [32]int
	i := 0
	for _, b := range seq {
		switch {
		case b == ';':
			i++
			if i >= len(params) {
				return
			}
		case b >= '0' && b <= '9':
			params[i] = min(65535, params[i]*10+int(b-'0'))
		default:
			return
		}
	}
	n := max(1, params[0])
	if final == 'h' || final == 'l' {
		for _, v := range params[:i+1] {
			e.mode(prefix, v, final == 'h')
		}
		return
	}
	if final == 'n' && (prefix == 0 || prefix == '?') {
		switch params[0] {
		case 5:
			e.reply("\x1b[0n")
		case 6:
			y := e.Y + 1
			if e.origin {
				y -= e.top
			}
			intro := "\x1b["
			if prefix == '?' {
				intro += "?"
			}
			e.reply(intro + strconv.Itoa(y) + ";" + strconv.Itoa(e.X+1) + "R")
		}
		return
	}
	if final == 'c' && params[0] == 0 {
		switch prefix {
		case 0:
			e.reply("\x1b[?1;2c")
		case '>':
			e.reply("\x1b[>0;0;0c")
		}
		return
	}
	if prefix == '?' && (final == 'K' || final == 'J') {
		prefix = 0
	}
	if prefix != 0 {
		return
	}
	switch final {
	case 's':
		e.saved = e.cursor
		return
	case 'u':
		e.cursor = e.saved
		return
	case 'b':
		if r := e.last; r != 0 {
			for range min(n, e.w) {
				e.printRune(r)
			}
		}
		return
	case 't':
		if params[0] == 18 {
			e.reply("\x1b[8;" + strconv.Itoa(e.h) + ";" + strconv.Itoa(e.w) + "t")
		}
		return
	}
	e.wrapX = 0
	switch final {
	case 'A', 'F':
		e.moveY(-n)
		if final == 'F' {
			e.X = 0
		}
	case 'B', 'E', 'e':
		e.moveY(n)
		if final == 'E' {
			e.X = 0
		}
	case 'C', 'a':
		e.X = min(e.w-1, e.X+n)
	case 'D':
		e.X = max(0, e.X-n)
	case 'G', 0x60:
		e.X = min(e.w-1, n-1)
	case 'H', 'f', 'd':
		if final != 'd' {
			e.X = clamp(params[1]-1, 0, e.w-1)
		}
		if e.origin {
			e.Y = min(e.bottom, e.top+n-1)
		} else {
			e.Y = min(e.h-1, n-1)
		}
	case 'I', 'Z':
		for range min(e.w, n) {
			e.tab(final == 'Z')
		}
	case 'g':
		switch params[0] {
		case 0:
			e.tabs[e.X] = false
		case 3:
			clear(e.tabs[:])
		}
	case 'J':
		switch params[0] {
		case 0:
			e.erase(e.editRow(e.Y), e.X, e.w)
			for y := e.Y + 1; y < e.h; y++ {
				e.erase(e.editRow(y), 0, e.w)
			}
		case 1:
			for y := 0; y < e.Y; y++ {
				e.erase(e.editRow(y), 0, e.w)
			}
			e.erase(e.editRow(e.Y), 0, e.X+1)
		case 2:
			for y := range e.rows {
				e.erase(e.editRow(y), 0, e.w)
			}
		case 3:
			if e.screen == e.primary {
				e.history, e.first = nil, 0
			}
		}
	case 'K':
		switch params[0] {
		case 0:
			e.erase(e.editRow(e.Y), e.X, e.w)
		case 1:
			e.erase(e.editRow(e.Y), 0, e.X+1)
		case 2:
			e.erase(e.editRow(e.Y), 0, e.w)
		}
	case 'X':
		e.erase(e.editRow(e.Y), e.X, min(e.X+n, e.w))
	case '@', 'P':
		e.shift(n, final == '@')
	case 'S', 'T':
		e.scroll(e.top, e.bottom, n, final == 'S', true)
	case 'L', 'M':
		if e.Y >= e.top && e.Y <= e.bottom {
			e.scroll(e.Y, e.bottom, n, final == 'M', false)
		}
	case 'r':
		bottom := params[1]
		if bottom == 0 {
			bottom = e.h
		}
		if n < bottom && bottom <= e.h {
			e.top, e.bottom = n-1, bottom-1
			e.home()
		}
	}
}
func (e *Emulator) mode(prefix byte, n int, on bool) {
	switch prefix {
	case 0:
		switch n {
		case 4:
			e.insert = on
		case 20:
			e.linefeed = on
		}
	case '?':
		switch n {
		case 1:
			e.appCursor = on
		case 6:
			e.origin = on
			e.home()
		case 7:
			e.nowrap = !on
			e.wrapX = 0
		case 25:
			e.hidden = !on
		case 47, 1047, 1049:
			if on && e.screen == e.primary {
				if e.alternate == nil {
					e.alternate = e.newScreen()
				} else if n == 1049 {
					e.resetScreen(e.alternate)
				}
				e.screen = e.alternate
			} else if !on {
				e.screen = e.primary
			}
		case 1048:
			if on {
				e.saved = e.cursor
			} else {
				e.cursor = e.saved
			}
		case 2004:
			e.paste = on
		}
	}
}
