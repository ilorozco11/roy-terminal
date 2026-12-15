package main

// Called under the mux lock. Layout and rendering follow the requested tile
// size, but a rejected PTY resize must not count as having applied that size.
// Retry once, then leave the request pending for the next reflow. Never hold
// the emulator lock while waiting on the native PTY.
func (p *pane) resize(w, h int) bool {
	p.mu.Lock()
	changed := p.emu.Width() != w || p.emu.Height() != h
	if changed {
		p.emu.Resize(w, h)
		p.version.Add(1)
	}
	p.mu.Unlock()
	if changed || p.resizePending {
		p.resizePending = false
		for range 2 {
			if p.closed.Load() || p.pt.Resize(w, h) == nil {
				return true
			}
		}
		p.resizePending = true
	}
	return !p.resizePending
}
