package main

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type gestureKind int

const (
	gestureNone gestureKind = iota
	gestureHeld
	gestureMove
	gestureResize
)

const gestureSlop = 4

type paneGesture struct {
	session, pane string
	kind          gestureKind
	byCtrl        bool
	edges         int
	x0, y0, x, y  float32
	moved         bool
	ended         bool
	canceled      bool
	splits        []gestureSplit
}

type gestureSplit struct {
	l     *proto.Layout
	ratio float64
	size  float32
}

func (a *App) gestureArmed(c *ui.Context, e *termEntry) bool {
	m := c.Modifiers()
	switch {
	case m&ui.Alt != 0 && m&(ui.Ctrl|ui.Shift|ui.Super) == 0:
		return a.set.AltDrag
	case m == ui.Cmd|ui.Shift:
		return true
	case m&ui.Ctrl != 0 && m&(ui.Alt|ui.Super) == 0:
		if e == nil || e.term == nil {
			return true
		}
		link, _, _ := e.term.HoveredLink()
		return link == ""
	}
	return false
}

func (a *App) gestureLayer(c *ui.Context, s *proto.Session, p *proto.Pane, e *termEntry) {
	g := &a.gest
	mine := g.kind != gestureNone && g.session == s.ID && g.pane == p.ID
	if !mine && !a.gestureArmed(c, e) {
		return
	}
	term := a.paneRef(p.ID).Bounds(c)
	card := a.paneRef("card-" + p.ID).Bounds(c)
	sid, pid := s.ID, p.ID
	l := ui.Box(c.Key("gesture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).KeepFocus()
	if mine {
		if g.kind != gestureHeld {
			x, y, _ := l.PointerPosition()
			a.gestureInput(sid, pid, ui.InputEvent{Kind: ui.InputPointerMove, X: x, Y: y}, term.X+x, term.Y+y, card)
		}
		a.gestureStep(c, s, p)
	}
	switch {
	case g.kind == gestureResize && mine:
		l.Cursor(cornerCursor(g.edges))
	case g.kind == gestureMove && mine:
		l.Cursor(ui.CursorGrabbing)
	default:
		l.Cursor(ui.CursorMove)
	}
	l.HandleInput(func(ev ui.InputEvent) bool {
		return a.gestureInput(sid, pid, ev, term.X+ev.X, term.Y+ev.Y, card)
	})
}

func cornerCursor(edges int) ui.Cursor {
	if edges == edgeTop|edgeLeft || edges == edgeBottom|edgeRight {
		return ui.CursorResizeNWSE
	}
	return ui.CursorResizeNESW
}

func (a *App) gestureInput(sid, pid string, ev ui.InputEvent, x, y float32, card ui.Rect) bool {
	g := &a.gest
	switch ev.Kind {
	case ui.InputPointerDown:
		m := ev.Mods
		switch {
		case ev.Button == 0 && m == ui.Cmd|ui.Shift:
			*g = paneGesture{session: sid, pane: pid, kind: gestureHeld}
			a.defer_(func() { a.toggleMultifocusPane(a.session(sid), pid) })
		case ev.Button == 0 && (m&ui.Alt != 0 || m&ui.Ctrl != 0 && m&ui.Shift == 0):
			*g = paneGesture{session: sid, pane: pid, kind: gestureMove, byCtrl: m&ui.Alt == 0, x0: x, y0: y, x: x, y: y}
		case ev.Button == 1 && m&ui.Alt != 0:
			edges := edgeRight
			if x < card.X+card.W/2 {
				edges = edgeLeft
			}
			if y < card.Y+card.H/2 {
				edges |= edgeTop
			} else {
				edges |= edgeBottom
			}
			*g = paneGesture{session: sid, pane: pid, kind: gestureResize, edges: edges, x0: x, y0: y, x: x, y: y}
		default:
			return false
		}
		a.defer_(func() {
			if s := a.session(sid); s != nil && a.focusOf(s) != pid {
				a.setFocus(s, pid)
				a.paneRef(pid).Focus()
			}
		})
		return true
	case ui.InputPointerMove:
		if g.kind == gestureNone || g.pane != pid || g.ended {
			return false
		}
		g.x, g.y = x, y
		if !g.moved && (abs32(x-g.x0) > gestureSlop || abs32(y-g.y0) > gestureSlop) {
			g.moved = true
		}
		return true
	case ui.InputPointerUp:
		if g.kind == gestureNone || g.pane != pid {
			return true
		}
		g.x, g.y = x, y
		g.ended, g.canceled = true, ev.Canceled
		return true
	}
	return false
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (a *App) gestureStep(c *ui.Context, s *proto.Session, p *proto.Pane) {
	g := &a.gest
	if g.kind == gestureMove && g.byCtrl && c.Modifiers()&ui.Ctrl == 0 {
		g.ended = true
	}
	floats := a.floatHere[p.ID] && s.Arrange != nil
	switch {
	case g.kind == gestureMove && floats && g.moved:
		a.floatGesture(c, s, p, 0)
	case g.kind == gestureResize && floats:
		a.floatGesture(c, s, p, g.edges)
	case g.kind == gestureResize && s.Layout != nil:
		a.splitGesture(c, s, p)
	}
	if g.ended {
		a.endGesture(c, s, p, floats)
	}
}

func (a *App) floatGesture(c *ui.Context, s *proto.Session, p *proto.Pane, edges int) {
	g, d := &a.gest, &a.fdrag
	if d.session != s.ID || d.pane != p.ID || d.el != "gesture" {
		r, ok := s.Arrange.Rects[p.ID]
		if !ok {
			return
		}
		if sr, moved := a.cascade(s, a.paneRef("arrange-"+s.ID).Bounds(c), s.Arrange.Float)[p.ID]; moved {
			r = sr
		}
		*d = floatDrag{session: s.ID, pane: p.ID, el: "gesture", edges: edges, start: r}
	}
	d.dx, d.dy = g.x-g.x0, g.y-g.y0
}

func (a *App) splitGesture(c *ui.Context, s *proto.Session, p *proto.Pane) {
	g := &a.gest
	if g.splits == nil {
		b := a.paneRef("tiles-" + s.ID).Bounds(c)
		if b.W <= 0 || b.H <= 0 {
			return
		}
		ew, eh := float64(b.W)+paneGap, float64(b.H)+paneGap
		var splits []fracSplit
		layoutFracs(s.Layout, frac{0, 0, 1, 1}, "g", func(string) bool { return false }, map[string]frac{}, map[string]frac{}, &splits)
		g.splits = []gestureSplit{}
		for _, l := range resizeSplits(s.Layout, p.ID, g.edges) {
			for _, sp := range splits {
				if sp.l != l {
					continue
				}
				size := float32(sp.r.h * eh)
				if l.Row {
					size = float32(sp.r.w * ew)
				}
				r := l.Ratio
				if r <= 0 || r >= 1 {
					r = 0.5
				}
				g.splits = append(g.splits, gestureSplit{l: l, ratio: r, size: size})
			}
		}
		if len(g.splits) > 0 {
			a.layoutDrag.session, a.layoutDrag.split = s.ID, "gesture"
		}
	}
	for _, sp := range g.splits {
		d := g.y - g.y0
		if sp.l.Row {
			d = g.x - g.x0
		}
		if sp.size > 0 {
			sp.l.Ratio = min(max(sp.ratio+float64(d/sp.size), 0.12), 0.88)
		}
	}
}

func resizeSplits(l *proto.Layout, pane string, edges int) []*proto.Layout {
	var col, row *proto.Layout
	for n := l; n != nil && !n.Leaf(); {
		inA := slices.Contains(n.A.Panes(), pane)
		switch {
		case n.Row && (edges&edgeRight != 0 && inA || edges&edgeLeft != 0 && !inA):
			col = n
		case !n.Row && (edges&edgeBottom != 0 && inA || edges&edgeTop != 0 && !inA):
			row = n
		}
		if inA {
			n = n.A
		} else if slices.Contains(n.B.Panes(), pane) {
			n = n.B
		} else {
			break
		}
	}
	var out []*proto.Layout
	for _, n := range []*proto.Layout{col, row} {
		if n != nil {
			out = append(out, n)
		}
	}
	return out
}

func (a *App) endGesture(c *ui.Context, s *proto.Session, p *proto.Pane, floats bool) {
	g := a.gest
	a.gest = paneGesture{}
	switch {
	case g.kind == gestureMove && floats:
		if a.fdrag.el == "gesture" && g.moved && !g.canceled {
			a.dropFloat(c, s, p)
		}
		a.fdrag = floatDrag{}
	case g.kind == gestureMove && g.moved && !g.canceled && s.Zoomed == "":
		if target, zone := a.gestureTarget(c, s, g); target != "" {
			sid, pane := s.ID, p.ID
			a.defer_(func() { a.movePane(sid, pane, target, zone) })
		}
	case g.kind == gestureResize && floats:
		if a.fdrag.el == "gesture" && g.moved && !g.canceled {
			a.dropFloat(c, s, p)
		}
		a.fdrag = floatDrag{}
	case g.kind == gestureResize:
		a.layoutDrag.session, a.layoutDrag.split = "", ""
		for _, sp := range g.splits {
			if g.canceled || !g.moved {
				sp.l.Ratio = sp.ratio
				continue
			}
			a.setSplitRatio(s, sp.l)
		}
	}
}

func (a *App) gestureTarget(c *ui.Context, s *proto.Session, g paneGesture) (string, dropZone) {
	for _, q := range s.Panes {
		if q.ID == g.pane {
			continue
		}
		b := a.paneRef("card-" + q.ID).Bounds(c)
		if b.W <= 0 || g.x < b.X || g.y < b.Y || g.x >= b.X+b.W || g.y >= b.Y+b.H {
			continue
		}
		return q.ID, zoneAt((g.x-b.X)/b.W, (g.y-b.Y)/b.H)
	}
	return "", zoneNone
}

func (a *App) gestureZone(c *ui.Context, s *proto.Session, p *proto.Pane) dropZone {
	g := a.gest
	if g.kind != gestureMove || !g.moved || g.session != s.ID || g.pane == p.ID || a.floatHere[g.pane] && s.Arrange != nil {
		return zoneNone
	}
	if t, z := a.gestureTarget(c, s, g); t == p.ID {
		return z
	}
	return zoneNone
}

func (a *App) gestureMoving(s *proto.Session, p *proto.Pane) bool {
	g := a.gest
	return g.kind == gestureMove && g.moved && g.session == s.ID && g.pane == p.ID && !(a.floatHere[p.ID] && s.Arrange != nil)
}
