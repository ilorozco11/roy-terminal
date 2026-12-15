package main

import uv "github.com/charmbracelet/ultraviolet"

type clippedCell struct {
	x, y int
	cell uv.Cell
}

// The emulator crops columns on shrink. Preserve just the removed, nonempty
// glyphs during horizontal splits/dragging. Do not touch alternate screens,
// height changes or grids with new child output: those own their redraw.
func (p *pane) resizeGrid(w, h int) {
	old := p.emu.Width()
	if h != p.emu.Height() || p.emu.IsAltScreen() {
		p.clipped = nil
		p.emu.Resize(w, h)
		return
	}
	if w < old {
		for y := 0; y < h; y++ {
			for x := max(0, w-1); x < old; x++ {
				c := p.emu.CellAt(x, y)
				if c != nil && c.Width > 0 && x+c.Width > w && c.Content != "" {
					p.clipped = append(p.clipped, clippedCell{x, y, *c})
				}
			}
		}
	}
	p.emu.Resize(w, h)
	if w > old && len(p.clipped) > 0 {
		pending := p.clipped[:0]
		for _, c := range p.clipped {
			if c.x+c.cell.Width > w {
				pending = append(pending, c)
				continue
			}
			p.emu.SetCell(c.x, c.y, &c.cell)
		}
		clear(p.clipped[len(pending):])
		p.clipped = pending
		if len(pending) == 0 {
			p.clipped = nil
		}
	}
}
