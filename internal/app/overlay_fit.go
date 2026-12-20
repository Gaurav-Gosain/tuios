package app

import "github.com/Gaurav-Gosain/tuios/internal/overlay"

const (
	minPanelRows = 3

	panelChromeRows = 4
)

func (m *OS) panelWidth(preferred int) int {
	return overlay.FitWidth(preferred, m.modalRoomWidth())
}

const modalClearMin = 72

// A tall panel keeps panelMarginRows free above and below it, so it does not
// cover the pane title row or the bottom border, while that still leaves
// panelClearMin rows.
const (
	panelMarginRows = 1
	panelClearMin   = 20
)

func (m *OS) modalRoomWidth() int {
	rw := m.GetRenderWidth()
	if rw <= 0 {
		return rw
	}
	r := m.viewReserve()
	side := max(r.Left, r.Right)
	if side == 0 {
		return rw
	}
	if room := rw - 2*(side+1); room >= modalClearMin {
		return room
	}
	return rw
}

func scrollWindow(scroll, selected, count, visible int) int {
	if count <= visible {
		return 0
	}
	scroll = min(selected, clampInt(scroll, 0, count-visible))
	if selected >= scroll+visible {
		scroll = selected - visible + 1
	}
	return clampInt(scroll, 0, count-visible)
}

func (m *OS) panelRoomHeight() int {
	rh := m.GetRenderHeight()
	if rh <= 0 {
		return rh
	}
	r := m.viewReserve()
	room := rh - r.Top - r.Bottom
	if room-2*panelMarginRows >= panelClearMin {
		room -= 2 * panelMarginRows
	}
	return max(room, 1)
}
