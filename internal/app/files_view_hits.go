package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func (m *OS) putFilesHits(z int) {
	e := &m.explorer
	s := m.hits.put(hitFiles)
	t := m.filesTabCur()
	w := m.GetRenderWidth()
	for i := len(t.sides[:]) - 1; i >= 0; i-- {
		sd := t.sides[:][i]
		if sd == nil || sd.box.w <= 0 || !t.shown() && i != t.focus {
			continue
		}
		b := overlay.Rect{X0: sd.box.x, Y0: sd.box.y, X1: sd.box.x + sd.box.w, Y1: sd.box.y + sd.box.h}
		band := func(y0, y1 int) overlay.Rect {
			return overlay.Rect{X0: b.X0, Y0: max(y0, b.Y0), X1: b.X1, Y1: min(y1, b.Y1)}
		}
		s.addPart(b, z, i, -1, partFilesSide)
		if sd.crumbsY > 0 {
			s.addPart(band(sd.crumbsY-1, sd.crumbsY), z, i, -1, partFilesMachine)
		}
		s.addPart(band(sd.crumbsY, sd.crumbsY+1), z, i, -1, partFilesCrumbs)
		for j := len(sd.crumbs) - 1; j >= 0; j-- {
			c := sd.crumbs[j]
			s.addPart(clipX(band(sd.crumbsY, sd.crumbsY+1), c.x0, c.x1), z, i, j, partFilesCrumb)
		}
		s.addPart(band(sd.rowsTop, sd.rowsTop+sd.rowsN), z, i, -1, partFilesRows)
	}
	if e.divX >= 0 {
		s.addPart(overlay.Rect{X0: e.divX - 1, Y0: e.tabsY + 2, X1: e.divX + 2, Y1: m.GetRenderHeight()}, z, -1, -1, partFilesDivider)
	}
	s.addPart(overlay.Rect{X0: 0, Y0: e.tabsY, X1: w, Y1: e.tabsY + 1}, z, -1, -1, partFilesBar)
	for i := len(e.tabHits) - 1; i >= 0; i-- {
		h := e.tabHits[i]
		s.addPart(overlay.Rect{X0: h.x0, Y0: e.tabsY, X1: h.x1, Y1: e.tabsY + 1}, z, -1, i, partFilesTab)
	}
	for i := len(e.segHits[:]) - 1; i >= 0; i-- {
		h := e.segHits[:][i]
		if h.x1 > h.x0 {
			s.addPart(overlay.Rect{X0: h.x0, Y0: e.tabsY, X1: h.x1, Y1: e.tabsY + 1}, z, -1, i, partFilesSeg)
		}
	}
	for i := len(e.copyHits) - 1; i >= 0; i-- {
		h := e.copyHits[i]
		s.addPart(overlay.Rect{X0: h.x0, Y0: h.y, X1: h.x1, Y1: h.y + 1}, z, -1, i, partFilesCopy)
	}
	s.addPart(overlay.Rect{X0: 0, Y0: e.hintsY, X1: w, Y1: e.hintsY + 1}, z, -1, -1, partFilesBar)
	if e.drag.dragging {
		for i := len(e.shelf) - 1; i >= 0; i-- {
			h := e.shelf[i]
			s.addPart(overlay.Rect{X0: h.x0, Y0: e.hintsY, X1: h.x1, Y1: e.hintsY + 1}, z, -1, i, partFilesShelf)
		}
		return
	}
	for i := len(e.hints) - 1; i >= 0; i-- {
		h := e.hints[i]
		s.addPart(overlay.Rect{X0: h.x0, Y0: e.hintsY, X1: h.x1, Y1: e.hintsY + 1}, z, -1, i, partFilesHint)
	}
}

func (m *OS) filesPartAt(x, y int) (frameHit, bool) {
	return m.hits.in(hitFiles, x, y)
}

func (m *OS) filesSideAt(x, y int) int {
	h, ok := m.hits.inWhere(hitFiles, x, y, func(h frameHit) bool { return h.part == partFilesSide })
	if !ok {
		return -1
	}
	return h.own
}

func clipX(r overlay.Rect, x0, x1 int) overlay.Rect {
	r.X0, r.X1 = max(r.X0, x0), min(r.X1, x1)
	return r
}
