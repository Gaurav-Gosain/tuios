package main

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type wsSlide struct {
	from     proto.Session
	to       int
	dir      float32
	w, h     float32
	since    time.Time
	shown    time.Time
	incoming *proto.Session
}

const slideLead = 8 * time.Millisecond

type leftWS struct {
	s  proto.Session
	at time.Time
}

const leftKeep = 60 * time.Second

var leftPrune *time.Timer

func (a *App) leaveWorkspace(old proto.Session) {
	if len(old.Panes) == 0 {
		return
	}
	if a.wsLeft == nil {
		a.wsLeft = map[string]leftWS{}
	}
	a.wsLeft[wsKey(old.ID, old.Workspace)] = leftWS{old, time.Now()}
	a.pruneLeft()
}

func (a *App) pruneLeft() {
	now := time.Now()
	last := map[string]time.Time{}
	for _, l := range a.wsLeft {
		if l.at.After(last[l.s.ID]) {
			last[l.s.ID] = l.at
		}
	}
	var gone []string
	var next time.Duration
	for k, l := range a.wsLeft {
		if l.at.Equal(last[l.s.ID]) {
			continue
		}
		if left := leftKeep - now.Sub(l.at); left > 0 {
			if next == 0 || left < next {
				next = left
			}
			continue
		}
		delete(a.wsLeft, k)
		for _, p := range l.s.Panes {
			gone = append(gone, p.ID)
		}
	}
	if len(gone) > 0 {
		live := map[string]bool{}
		for _, s := range a.st.Sessions {
			for _, p := range s.Panes {
				live[p.ID] = true
			}
		}
		a.heldPanes(live)
		for _, id := range gone {
			if !live[id] {
				a.dropTerm(id)
			}
		}
	}
	if leftPrune != nil {
		leftPrune.Stop()
		leftPrune = nil
	}
	if next > 0 {
		leftPrune = time.AfterFunc(next+time.Second, func() { a.update(a.pruneLeft) })
	}
}

func wsKey(session string, n int) string { return session + "\x00" + strconv.Itoa(n) }

func stillLeft(s *proto.Session, left proto.Session) bool {
	n := 0
	for _, p := range s.Others {
		if p.Workspace == left.Workspace {
			n++
			if left.PaneByID(p.ID) == nil {
				return false
			}
		}
	}
	return n == len(left.Panes)
}

func (a *App) slideNow(s *proto.Session, n int) {
	l, ok := a.wsLeft[wsKey(s.ID, n)]
	left := l.s
	if ok && !stillLeft(s, left) {
		delete(a.wsLeft, wsKey(s.ID, n))
		ok = false
	}
	if !ok || a.calm || len(s.Panes) == 0 || a.area.W <= 0 {
		return
	}
	if a.slides == nil {
		a.slides = map[string]*wsSlide{}
	}
	dir := float32(1)
	if n < s.Workspace {
		dir = -1
	}
	from := *s
	from.Panes = slices.Clone(s.Panes)
	from.Layout = s.Layout.Clone()
	now := time.Now()
	a.slides[s.ID] = &wsSlide{from: from, to: n, dir: dir, w: a.area.W + cardGap, h: a.area.H, since: now,
		shown: now.Add(-slideLead), incoming: &left}
	holdLeases(motionLayout.Duration)
}

func (a *App) startSlide(old proto.Session, to int) {
	if a.calm || len(old.Panes) == 0 {
		return
	}
	if sl := a.slides[old.ID]; sl != nil && sl.to == to && sl.incoming != nil {
		return
	}
	if a.slides == nil {
		a.slides = map[string]*wsSlide{}
	}
	dir := float32(1)
	if to < old.Workspace {
		dir = -1
	}
	a.slides[old.ID] = &wsSlide{from: old, to: to, dir: dir, w: a.area.W + cardGap, h: a.area.H, since: time.Now()}
}

func (a *App) slideOf(c *ui.Context, s *proto.Session) (*wsSlide, float32) {
	sl := a.slides[s.ID]
	if sl == nil {
		return nil, 1
	}
	if s.Workspace != sl.to && sl.incoming == nil {
		if time.Since(sl.since) > holdMax+time.Second {
			delete(a.slides, s.ID)
		}
		return nil, 1
	}
	if sl.incoming != nil && s.Workspace != sl.to && time.Since(sl.since) > holdMax {
		delete(a.slides, s.ID)
		return nil, 1
	}
	if sl.w <= cardGap || c.Preferences().ReduceMotion || c.Instant() {
		delete(a.slides, s.ID)
		return nil, 1
	}
	if sl.shown.IsZero() {
		sl.shown = c.Now()
		holdLeases(motionLayout.Duration)
	}
	t := float32(c.Now().Sub(sl.shown)) / float32(motionLayout.Duration)
	k := easeOut(min(max(t, 0), 1))
	if (t >= 1 || (1-k)*sl.w < 0.5) && s.Workspace == sl.to {
		delete(a.slides, s.ID)
		return nil, 1
	}
	if t >= 1 {
		return sl, 1
	}
	c.AnimationFrame()
	return sl, k
}

func (a *App) frozenPanes(c *ui.Context, pal *palette, s *proto.Session, key string, x, w, h float32) {
	out := ui.Box(c.Key(key)).Absolute().Left(0).Top(0).Width(w-cardGap).Height(h).
		Translate(x, 0).Cache().IgnoreInput(true)
	ew, eh := float64(w), float64(h)+paneGap
	rects := map[string]frac{}
	whole := frac{0, 0, 1, 1}
	switch z := s.PaneByID(s.Zoomed); {
	case z != nil:
		rects[z.ID] = whole
	case s.Arrange != nil && len(s.Arrange.Rects) > 0:
		box := s.Arrange.Box
		bw, bh := float64(max(box.W, 1)), float64(max(box.H, 1))
		for id, r := range s.Arrange.Rects {
			rects[id] = frac{float64(r.X-box.X) / bw, float64(r.Y-box.Y) / bh, float64(r.W) / bw, float64(r.H) / bh}
		}
	case s.Layout != nil && len(s.Panes) > 1:
		var splits []fracSplit
		layoutFracs(s.Layout, whole, "", func(string) bool { return false }, rects, map[string]frac{}, &splits)
	default:
		if p := s.FocusPane(); p != nil {
			rects[p.ID] = whole
		}
	}
	out.Children(func() {
		for i := range s.Panes {
			p := &s.Panes[i]
			r, ok := rects[p.ID]
			if !ok {
				continue
			}
			x0, y0 := math.Round(r.x*ew), math.Round(r.y*eh)
			x1, y1 := math.Round((r.x+r.w)*ew-paneGap), math.Round((r.y+r.h)*eh-paneGap)
			card := ui.Column(c.Key("out-" + p.ID)).Absolute().Left(float32(x0)).Top(float32(y0)).
				Width(float32(max(x1-x0, 0))).Height(float32(max(y1-y0, 0))).Radius(rPane).Clip().Background(pal.card)
			paned(card, pal).Children(func() {
				ui.Row(c).Height(headerH).Shrink(0).AlignItems(ui.Center).Padding(0, 10, 0, 16).Gap(sp2).Children(func() {
					a.paneIcon(c, pal, p, 14)
					oneLine(c, p.PaneName(), fsBody, wSemibold).TextColor(pal.text)
				})
				if e := a.terms[p.ID]; e != nil && e.term != nil {
					if auditPane != nil {
						auditPane(p.ID, "copy", e.term)
					}
					ui.Box(c).Grow(1).MinHeight(0).Children(func() {
						terminal.View(c.Key("term"), e.term).Fill()
					})
				}
			})
		}
	})
}
