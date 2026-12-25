package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func dockCell(x0, x1, y int) overlay.Rect {
	return overlay.Rect{X0: x0, Y0: y, X1: x1, Y1: y + 1}
}

func (m *OS) putDockHits() {
	s := m.hits.put(hitDock)
	z := config.ZIndexDock
	for i := len(m.dockItemHits) - 1; i >= 0; i-- {
		h := m.dockItemHits[i]
		s.addPart(dockCell(h.X0, h.X1, h.Y), z, -1, i, partDockItem)
	}
	if h := m.dockOverflowHit; h.Active {
		s.addPart(dockCell(h.X0, h.X1, h.Y), z, -1, -1, partDockOverflow)
	}
	for i := len(m.dockWorkspaceHits) - 1; i >= 0; i-- {
		h := m.dockWorkspaceHits[i]
		s.addPart(dockCell(h.X0, h.X1, h.Y), z, -1, i, partDockWorkspace)
	}
	for i := len(m.dockWorkspaceArrowHits) - 1; i >= 0; i-- {
		h := m.dockWorkspaceArrowHits[i]
		s.addPart(dockCell(h.X0, h.X1, h.Y), z, -1, i, partDockArrow)
	}
	for i := len(m.dockCustomHits) - 1; i >= 0; i-- {
		h := m.dockCustomHits[i]
		s.addPart(dockCell(h.X0, h.X1, h.Y), z, -1, i, partDockCustom)
	}
	for i := len(m.dockSessionHits) - 1; i >= 0; i-- {
		h := m.dockSessionHits[i]
		s.addPart(dockCell(h.X0, h.X1, h.Y), z, -1, i, partDockSession)
	}
}

func (m *OS) dockPartAt(x, y int, part hitPart) (int, bool) {
	h, ok := m.hits.in(hitDock, x, y)
	if !ok || h.part != part {
		return -1, false
	}
	return h.ref, true
}
