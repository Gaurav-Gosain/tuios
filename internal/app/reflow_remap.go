package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
)

func (m *OS) setupReflowRemap(window *terminal.Window) {
	if window == nil || window.Terminal == nil {
		return
	}
	id := window.ID
	kp, ts := m.KittyPassthrough, m.TextSizingState
	window.Terminal.SetReflowFunc(func(remap func(absLine int) int) {
		if kp != nil {
			kp.remapLines(id, remap)
		}
		if ts != nil {
			ts.remapLines(id, remap)
		}
	})
}

func (m *OS) setupLineShift(window *terminal.Window) {
	if window == nil || window.Terminal == nil || m.KittyPassthrough == nil {
		return
	}
	kp := m.KittyPassthrough
	window.Terminal.SetLineShiftFunc(func(alt bool, y, n int, area uv.Rectangle) {
		if kp.placed.Load() {
			kp.shiftLines(window.ID, alt, window.TopRowNumber(), y, n, area)
		}
	})
}

func (kp *KittyPassthrough) remapLines(id string, remap func(absLine int) int) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	for _, p := range kp.placements[id] {
		if !p.PlacedOnAltScreen {
			p.AbsoluteLine = remap(p.AbsoluteLine)
		}
	}
}

func (kp *KittyPassthrough) shiftLines(id string, alt bool, top, y, n int, area uv.Rectangle) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	if alt {
		top = 0
	}
	for key, p := range kp.placements[id] {
		row, rows := p.AbsoluteLine-top, max(p.Rows, 1)
		inside := row >= y || y == area.Min.Y && row+rows > y
		if p.PlacedOnAltScreen != alt || !inside || row >= area.Max.Y ||
			p.GuestX < area.Min.X || p.GuestX >= area.Max.X {
			continue
		}
		row += n
		if row+rows <= area.Min.Y || row >= area.Max.Y {
			if !p.Hidden {
				kp.deleteOnePlacement(p)
			}
			kp.dropPlacement(id, key)
			continue
		}
		p.AbsoluteLine += n
	}
}

func (ts *TextSizingState) remapLines(id string, remap func(absLine int) int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, p := range ts.placements[id] {
		p.AbsLine = remap(p.AbsLine)
	}
}
