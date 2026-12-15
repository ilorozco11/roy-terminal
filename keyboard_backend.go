package main

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
)

func (p *pane) keyboardModes() inputModes { return p.modes }

func (p *pane) installModeTracking() {
	toggle := func(on bool) func(ansi.Mode) {
		return func(mode ansi.Mode) {
			switch mode {
			case ansi.ModeCursorKeys:
				p.modes.appCursor = on
			case ansi.ModeBracketedPaste:
				p.modes.bracketed = on
			}
		}
	}
	p.emu.SetCallbacks(vt.Callbacks{EnableMode: toggle(true), DisableMode: toggle(false)})
}
