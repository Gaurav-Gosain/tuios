package app

import (
	"fmt"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const navLayoutGrid = "grid"

type navGridSize struct {
	cols, rows int
}

func (s navGridSize) capacity() int { return s.cols * s.rows }

func (m *OS) gridSize(n int) navGridSize {
	width, _, _, lines, _ := m.navigatorGeometry()
	cols := 1
	for cols*cols < n && cols < min(5, width/24) {
		cols++
	}
	rows := max(1, min((n+cols-1)/cols, (lines+2)/5, 5))
	return navGridSize{cols, rows}
}

func (m *OS) navGrid() bool {
	return m.navigator.open && m.navigator.layout == navLayoutGrid && !m.navSearch()
}

// NavigatorGridArrow moves within the grid. Other layouts keep their list keys.
func (m *OS) NavigatorGridArrow(key string) bool {
	if !m.navGrid() {
		return false
	}
	n := m.NavigatorRowCount()
	cols := m.gridSize(n).cols
	i := m.navigator.list.Cursor
	switch key {
	case "left", "h":
		if i%cols > 0 {
			i--
		}
	case "right", "l":
		if (i+1)%cols != 0 {
			i++
		}
	case "up", "k":
		i -= cols
	case "down", "j":
		if (i/cols+1)*cols < n {
			i = min(i+cols, n-1)
		}
	default:
		return false
	}
	m.NavigatorSelect(i)
	return true
}

func (m *OS) renderNavigatorGrid(rows []navRow, width, lines int, hints []overlay.Hint) (string, overlay.Geometry, []overlayRowHit) {
	pal := m.overlayUI()
	bg := pal.Surface
	nav := &m.navigator
	g := m.gridSize(len(rows))
	count := g.capacity()
	nav.list.Fit(len(rows), count)
	first := nav.list.Cursor / count * count
	nav.list.Scroll = first
	end := min(len(rows), first+count)
	note := fmt.Sprintf("%d-%d of %d", first+1, end, len(rows))
	body := overlay.Box{Title: "Search", Note: note, Width: width - 2, Lines: []string{m.navigatorSearchLine(width-2, bg, pal)}, Active: nav.searching}.Render(bg, pal)
	grid := make([]string, lines+2)
	if nav.gridVisible == nil {
		nav.gridVisible = make(map[string]bool, count)
	} else {
		clear(nav.gridVisible)
	}
	hits := make([]overlayRowHit, 0, end-first)
	for i := first; i < end; i++ {
		idx := i - first
		col, row := idx%g.cols, idx/g.cols
		left, right := width*col/g.cols, width*(col+1)/g.cols
		top, bottom := len(grid)*row/g.rows, len(grid)*(row+1)/g.rows
		w, h := right-left-2, bottom-top-2
		r := rows[i]
		s := &nav.sessions[r.Session]
		name := printableTitle(s.label())
		var screen []string
		if r.Kind == navRowPane {
			p := &s.Panes[r.Pane]
			name = "w" + m.navWorkspaceName(s, r.Workspace) + " · " + printableTitle(s.paneName(p))
			if !s.Current {
				name = printableTitle(s.label()) + " / " + name
			}
			if s.Current && !m.privacy.on {
				nav.gridVisible[p.ID] = true
			}
			screen = m.navigatorScreen(s, p, w, h)
		}
		if len(screen) > h {
			screen = screen[:h]
		}
		for len(screen) < h {
			screen = append(screen, "")
		}
		active := i == nav.list.Cursor
		label := navQuickKey(idx)
		if label != "" {
			name = label + " " + name
		}
		if m.navMarkedRow(r) {
			name = "* " + name
		}
		if active {
			name = "› " + name
		}
		box := overlay.Box{Title: name, Width: w, Lines: screen, Active: active}.Render(bg, pal)
		for offset, l := range box {
			grid[top+offset] += l
		}
		hits = append(hits, overlayRowHit{Idx: i, Focus: active, Rect: overlay.Rect{X0: left, X1: right, Y0: len(body) + top, Y1: len(body) + bottom}})
	}

	content, geo := m.kitLinesPanel("navigator", "Navigator · grid", width, append(body, grid...), hints, "")
	for i := range hits {
		r := &hits[i].Rect
		r.X0 += geo.BodyX
		r.X1 += geo.BodyX
		r.Y0 += geo.BodyY
		r.Y1 += geo.BodyY
	}
	return content, geo, hits
}
