package main

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func (a *App) recentPane(s *proto.Session, back bool) {
	if s == nil {
		return
	}
	ids := slices.Clone(a.lru)
	if !back {
		slices.Reverse(ids)
	}
	for _, id := range ids {
		if id != a.focusOf(s) && s.PaneByID(id) != nil {
			a.setFocus(s, id)
			a.focusTerminal()
			return
		}
	}
}

func (a *App) swapDirection(s *proto.Session, dir string) {
	if s == nil {
		return
	}
	pane := a.focusOf(s)
	target := ""
	if s.Arrange != nil {
		target = arrangedNeighbour(s, pane, dir)
	}
	if target == "" && s.Layout != nil {
		target = s.Layout.Neighbor(pane, dir)
	}
	if target != "" {
		a.movePane(s.ID, pane, target, zoneSwap)
	}
}

func (a *App) resizeDirection(s *proto.Session, dir string) {
	if s == nil {
		return
	}
	pane := a.focusOf(s)
	p := s.PaneByID(pane)
	if p == nil {
		return
	}
	edges, size, step := edgeLeft|edgeRight, p.Cols, 2
	if dir == "up" || dir == "down" {
		edges, size, step = edgeTop|edgeBottom, p.Rows, 1
	}
	if dir == "up" || dir == "left" {
		step = -step
	}
	if size < 1 {
		return
	}
	for _, l := range resizeSplits(s.Layout, pane, edges) {
		share := l.Ratio
		if !slices.Contains(l.A.Panes(), pane) {
			share = 1 - share
		}
		l.Ratio = min(.88, max(.12, l.Ratio+float64(step)*share/float64(size)))
		a.setSplitRatio(s, l)
	}
}

func (a *App) rememberClosed(s *proto.Session, next *proto.Session) {
	if next == nil || len(next.Panes) >= len(s.Panes) || next.Workspace != s.Workspace {
		return
	}
	for _, p := range s.Panes {
		if next.PaneByID(p.ID) == nil && p.Host == "" {
			a.closedPane = proto.CreateParams{Split: s.ID, Dir: p.Dir, URL: p.URL}
			return
		}
	}
}
