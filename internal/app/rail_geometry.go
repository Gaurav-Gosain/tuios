package app

type railGeometry struct {
	side   sidebarEdge
	x, top int
	height int
}

func (m *OS) railPanelGeometry(w int) railGeometry {
	if f := m.railStandalone; f != nil {
		return railGeometry{side: sidebarLeft, height: f.height}
	}
	side := m.legacySidebarEdge()
	if m.sidebarDrawing {
		side = m.sidebarDrawingEdge
	}
	return railGeometry{
		side:   side,
		x:      sidebarEdgeX(side, w, m.GetRenderWidth()),
		top:    m.viewReserve().Top,
		height: m.ViewUsableHeight(),
	}
}
