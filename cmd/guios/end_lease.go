package main

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type leaseMath struct {
	scale      float32
	inset      map[[3]bool][2]float32
	area       map[string][2]float64
	right      map[string]bool
	sent       map[string]string
	pending    map[string][2]int
	restBefore bool
}

var cellPx struct {
	mu   sync.Mutex
	w, h int
}

var tilesMoving atomic.Bool

var (
	winResizing atomic.Bool
	winHold     atomic.Int64
)

func noteCell(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	cellPx.mu.Lock()
	cellPx.w, cellPx.h = w, h
	cellPx.mu.Unlock()
}

func tileKind(t frac, right bool) [3]bool {
	const eps = 1e-6
	return [3]bool{t.y < eps, t.x < eps, t.x+t.w > 1-eps && right}
}

func tileBox(t frac, ew, eh float64) (w, h float32) {
	x0, y0 := math.Round(t.x*ew), math.Round(t.y*eh)
	x1, y1 := math.Round((t.x+t.w)*ew-paneGap), math.Round((t.y+t.h)*eh-paneGap)
	return float32(max(x1-x0, 0)), float32(max(y1-y0, 0))
}

func (m *leaseMath) gridFor(w, h float32) (cols, rows int, ok bool) {
	cellPx.mu.Lock()
	cw, ch := cellPx.w, cellPx.h
	cellPx.mu.Unlock()
	s := m.scale
	if s <= 0 || cw <= 0 || ch <= 0 || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	round := func(v float32) int { return int(math.Round(float64(v))) }
	ox, oy := round(termPadX*s), round(termPadY*s)
	cols = max((round(w*s)-2*ox)/cw, 1)
	rows = max((round(h*s)-2*oy)/ch, 1)
	return cols, rows, true
}

func (a *App) learnTiles(c *ui.Context, sid string, target map[string]frac, ew, eh float64, right bool) {
	m := &a.lease
	if m.area == nil {
		m.area, m.right, m.inset = map[string][2]float64{}, map[string]bool{}, map[[3]bool][2]float32{}
	}
	m.area[sid], m.right[sid] = [2]float64{ew, eh}, right
	for id, t := range target {
		if e := a.terms[id]; e == nil || e.term == nil {
			continue
		}
		tb := a.paneRef(id).Bounds(c)
		w, h := tileBox(t, ew, eh)
		if tb.W <= 0 || tb.H <= 0 || tb.W > w || tb.H > h {
			continue
		}
		m.inset[tileKind(t, right)] = [2]float32{w - tb.W, h - tb.H}
	}
}

func (a *App) sendEndGrids(sid string, target map[string]frac, ew, eh float64, right bool) {
	m := &a.lease
	if len(m.inset) == 0 {
		return
	}
	type grid struct {
		id         string
		cols, rows int
	}
	var gs []grid
	for id, t := range target {
		in, ok := m.inset[tileKind(t, right)]
		if !ok {
			for _, v := range m.inset {
				in, ok = v, true
				break
			}
		}
		w, h := tileBox(t, ew, eh)
		cols, rows, known := m.gridFor(w-in[0], h-in[1])
		if !ok || !known {
			return
		}
		gs = append(gs, grid{id, cols, rows})
	}
	slices.SortFunc(gs, func(x, y grid) int {
		if x.id < y.id {
			return -1
		}
		return 1
	})
	sig := fmt.Sprint(gs)
	if m.sent == nil {
		m.sent = map[string]string{}
	}
	if m.sent[sid] == sig {
		return
	}
	m.sent[sid] = sig
	for _, g := range gs {
		a.endLease(g.id, g.cols, g.rows)
	}
}

func (a *App) endLease(id string, cols, rows int) {
	if e := a.terms[id]; e != nil && e.gate != nil {
		e.gate.sendEnd(cols, rows)
		return
	}
	if a.lease.pending == nil {
		a.lease.pending = map[string][2]int{}
	}
	a.lease.pending[id] = [2]int{cols, rows}
}

func (a *App) attachedEnd(id string, g *gated) {
	if p, ok := a.lease.pending[id]; ok {
		delete(a.lease.pending, id)
		g.sendEnd(p[0], p[1])
	}
}

func (a *App) stateEndGrids(s *proto.Session) {
	m := &a.lease
	if s == nil || s.ID != a.selected || winResizing.Load() {
		return
	}
	area, ok := m.area[s.ID]
	if !ok || s.Zoomed != "" || a.narrowed[s.ID] || a.guesses[s.ID] != nil || a.slides[s.ID] != nil {
		return
	}
	if s.LayoutMode != "" && s.LayoutMode != "bsp" {
		return
	}
	target := map[string]frac{}
	whole := frac{0, 0, 1, 1}
	switch {
	case s.Layout != nil && len(s.Panes) > 1:
		var splits []fracSplit
		layoutFracs(s.Layout, whole, "split-"+s.ID, func(string) bool { return false }, target, map[string]frac{}, &splits)
	case s.FocusPane() != nil:
		target[s.FocusPane().ID] = whole
	}
	for id := range target {
		if s.PaneByID(id) == nil {
			delete(target, id)
		}
	}
	if len(target) > 0 {
		a.sendEndGrids(s.ID, target, area[0], area[1], m.right[s.ID])
	}
}

const endGridFresh = 2 * time.Second

func (g *gated) sendEnd(cols, rows int) {
	cellPx.mu.Lock()
	cw, ch := cellPx.w, cellPx.h
	cellPx.mu.Unlock()
	l := [4]int{cols, rows, cw, ch}
	g.lmu.Lock()
	g.end, g.endAt = l, time.Now()
	g.lmu.Unlock()
	_ = g.send(l)
}

func (g *gated) endFor() ([4]int, bool) {
	g.lmu.Lock()
	defer g.lmu.Unlock()
	return g.end, !g.endAt.IsZero() && time.Since(g.endAt) < endGridFresh
}

func (g *gated) send(l [4]int) error {
	g.lmu.Lock()
	if g.lastSent == l {
		g.lmu.Unlock()
		return nil
	}
	g.lastSent = l
	g.lmu.Unlock()
	return g.Stream.ResizePixels(l[0], l[1], l[2], l[3])
}
