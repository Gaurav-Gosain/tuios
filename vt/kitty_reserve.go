package vt

import (
	"encoding/binary"

	uv "github.com/charmbracelet/ultraviolet"
)

// KittyPlacementCells returns the rows and columns a placement covers, as a
// kitty terminal works them out: the c= and r= keys, or the image's pixels
// (the source rectangle, else s= and v=, else a PNG's header) over the cell
// size, scaled by the one of c= and r= that is set. It returns 0, 0 when the
// size cannot be known, as for a=p of an image whose upload named no size.
func KittyPlacementCells(cmd *KittyCommand, cellW, cellH int) (rows, cols int) {
	if cmd == nil || cellW <= 0 || cellH <= 0 {
		return 0, 0
	}
	if cmd.Columns > 0 && cmd.Rows > 0 {
		return cmd.Rows, cmd.Columns
	}
	w, h := cmd.Width, cmd.Height
	if (w <= 0 || h <= 0) && cmd.Format == KittyFormatPNG && len(cmd.pngHead) >= 24 {
		w, h = int(binary.BigEndian.Uint32(cmd.pngHead[16:])), int(binary.BigEndian.Uint32(cmd.pngHead[20:]))
	}
	if cmd.SourceWidth > 0 {
		w = cmd.SourceWidth
	}
	if cmd.SourceHeight > 0 {
		h = cmd.SourceHeight
	}
	if w <= 0 || h <= 0 || w > 1<<20 || h > 1<<20 {
		return 0, 0
	}
	switch {
	case cmd.Columns > 0:
		w2 := cmd.Columns * cellW
		w, h = w2, h*w2/w
	case cmd.Rows > 0:
		h2 := cmd.Rows * cellH
		w, h = w*h2/h, h2
	}
	xo, yo := min(max(cmd.XOffset, 0), cellW-1), min(max(cmd.YOffset, 0), cellH-1)
	return (h + yo + cellH - 1) / cellH, (w + xo + cellW - 1) / cellW
}

func (cmd *KittyCommand) movesPastImage() bool {
	return cmd != nil && cmd.CursorMove != 1 && !cmd.Virtual &&
		(cmd.Action == KittyActionTransmitPlace || cmd.Action == KittyActionPlace)
}

// ReserveKittyPlacement lays out a kitty placement in the grid: the cells it
// covers become reserved image cells, and the cursor moves past it as a kitty
// terminal moves it. It does nothing for a command that places nothing at the
// cursor, one that keeps the cursor (C=1), a virtual placement (U=1), or a
// size it cannot work out. A chunked upload is laid out at its first chunk,
// which carries the keys; the cursor does not move between chunks.
func (e *Emulator) ReserveKittyPlacement(cmd *KittyCommand) {
	if !cmd.movesPastImage() {
		return
	}
	cellW, cellH := e.CellSize()
	rows, cols := KittyPlacementCells(cmd, cellW, cellH)
	if rows <= 0 || cols <= 0 {
		return
	}
	e.layOutKittyImage(rows, cols, true)
}

// ReserveKittyImageSpace moves the cursor past an image rows by cols cells at
// the cursor, as a kitty terminal does and as ReserveKittyPlacement does,
// without marking the cells. A client that draws the image itself (the TUI's
// passthrough) lays its grid out with it, so its rows agree with the daemon's
// grid, which a reattach or a resize snapshot brings back.
func (e *Emulator) ReserveKittyImageSpace(rows, cols int) {
	if rows <= 0 || cols <= 0 {
		return
	}
	e.layOutKittyImage(rows, cols, false)
}

func (e *Emulator) layOutKittyImage(rows, cols int, mark bool) {
	startX, startY := e.scr.CursorPosition()
	height, width := e.scr.Height(), e.scr.Width()
	scroll := 0
	if startY+rows > height {
		scroll = min(startY+rows-height, maxReserveScroll)
		e.scr.withBlankPen(func() {
			for range scroll {
				e.scr.ScrollUp(1)
			}
		})
	}
	top := startY - scroll
	if mark {
		for r := range min(rows, SixelMaxCells) {
			y := top + r
			if y < 0 || y >= height {
				continue
			}
			for c := range min(cols, SixelMaxCells) {
				x := startX + c
				if x >= width {
					break
				}
				cell := uv.Cell{Content: SixelMarker(0, r, c), Width: 1}
				var old uv.Cell
				if e.scr.buf.cellInto(x, y, &old) {
					cell.Style.Bg = old.Style.Bg
				}
				e.scr.SetCell(x, y, &cell)
			}
		}
	}
	y := min(max(top+rows-1, 0), height-1)
	x := startX + cols
	if x >= width {
		x = 0
		if y == height-1 {
			e.scr.withBlankPen(func() { e.scr.ScrollUp(1) })
		} else {
			y++
		}
	}
	e.scr.setCursor(x, y, false)
	e.atPhantom = false
}
