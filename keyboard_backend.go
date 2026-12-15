package main

func (p *pane) keyboardModes() inputModes {
	return inputModes{bracketed: p.emu.BracketedPaste(), appCursor: p.emu.ApplicationCursor()}
}
