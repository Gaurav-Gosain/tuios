//go:build mygo0

package phone

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	moveTime  = 150 * time.Millisecond
	moveWait  = time.Second
	stageWait = 1500 * time.Millisecond
	leaveWait = 3 * time.Second
)

type paneMove struct {
	from string
	to   Route
	at   time.Time
}

type shownTerm struct {
	key string
	ps  paneState
}

type paneFade struct {
	to  string
	old Pane
	ps  paneState
	at  time.Time
}

type stageEase struct {
	pane string
	out  bool
	at   time.Time
	then func()
}

func (a *App) shownPane() (Route, bool) {
	top := a.top()
	if top == nil || top.Kind != routePane && top.Kind != routeSession {
		return Route{}, false
	}
	r := *top
	if f := a.stageFocus; r.Window == "" && f != nil && f.Machine == r.Machine && f.Session == r.Session {
		r.Window = f.Window
	}
	return r, true
}

func (a *App) startMove(from string, to Route) {
	a.leaving = ""
	a.move = &paneMove{from: from, to: to, at: a.now()}
	p := a.pane(to)
	switch ps := &a.shown.ps; {
	case to.Kind != routePane:
	case a.shown.key == from && !ps.look && a.fits(to.key()):
		fitTo(p, ps)
	default:
		p.Fit(0, 0)
	}
	a.redraw()
}

func (a *App) goTo(r Route, id, title string) bool {
	top := a.top()
	if top == nil || top.Machine != r.Machine || top.Session != r.Session {
		return false
	}
	to := Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: id, Title: title}
	switch {
	case top.Kind == routeSession && a.lay.Panes == 1, top.Kind != routeSession && top.Kind != routePane:
		return false
	case top.Kind == routeSession || a.lay.Panes != 1:
		to.Kind, to.Title = routeSession, r.Session
	}
	from, _ := a.shownPane()
	a.titles[to.key()] = title
	a.startMove(from.key(), to)
	return true
}

func (a *App) stepMove(c *ui.Context) {
	if a.leaving != "" && a.now().Sub(a.leavingAt) > leaveWait {
		a.leaving = ""
	}
	mv := a.move
	if mv == nil {
		return
	}
	cur, ok := a.shownPane()
	if !ok || cur.key() != mv.from {
		a.move = nil
		return
	}
	wait := stageWait
	if cur.Kind == routePane {
		if a.moveReady() {
			a.commitMove()
			return
		}
		wait = moveWait
	}
	if left := wait - a.now().Sub(mv.at); left > 0 {
		c.After(left)
		return
	}
	a.commitMove()
}

func (a *App) moveReady() bool {
	mv := a.move
	if mv == nil || a.now().Sub(mv.at) >= moveWait {
		return true
	}
	return frameText(a.pane(mv.to).Term().Frame(), 0, 0) != ""
}

func (a *App) commitMove() {
	mv := a.move
	a.move = nil
	top := a.top()
	old := a.panes[mv.from]
	if mv.to.Kind == routePane {
		if old != nil && !old.Closed() && a.curPane != nil {
			prev := *a.curPane
			a.lastPane = &prev
		}
		pane := mv.to
		a.curPane = &pane
	}
	*top = mv.to
	key := top.key()
	if a.typing != "" {
		a.typing = key
	}
	a.focusTerm = key
	a.used()
	if old != nil && top.Kind == routePane && a.shown.key == mv.from && !a.still {
		a.fade = &paneFade{to: key, old: old, ps: a.shown.ps, at: a.now()}
	}
}

func (a *App) moving(key string) bool {
	return a.leaving == key || a.move != nil && a.move.from == key
}

func (a *App) drawFade(c *ui.Context, s *Style, key string) {
	f := a.fade
	if f == nil || f.to != key {
		return
	}
	left := 1 - float32(a.now().Sub(f.at))/float32(moveTime)
	if left <= 0 {
		a.fade = nil
		return
	}
	ui.Box(c.Key("fade")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Opacity(left).Draw(func(pt *ui.Painter, rect ui.Rect) {
		ps := f.ps
		a.drawTerm(pt, rect, s, f.old.Term(), &ps)
	})
	c.Invalidate()
}

func (a *App) stageRoute(r Route) Route {
	if mv := a.move; mv != nil && mv.to.Kind == routeSession && mv.to.Machine == r.Machine && mv.to.Session == r.Session {
		r.Window = mv.to.Window
	}
	return r
}

func (a *App) putTree(st *stageState, tree *Tree, workspace int, put func()) {
	was, now := st.tree.Leaves(), tree.Leaves()
	without := func(xs, ys []string) []string {
		return slices.DeleteFunc(slices.Clone(xs), func(x string) bool { return slices.Contains(ys, x) })
	}
	gone, came := without(was, now), without(now, was)
	if workspace != st.workspace && len(was) > 0 && !a.moveReady() {
		st.hold = put
		return
	}
	if len(was) == 0 || len(now) == 0 || workspace != st.workspace || st.enlarged || a.still || len(gone)+len(came) != 1 {
		put()
		return
	}
	if len(gone) == 1 {
		st.ease = &stageEase{pane: gone[0], out: true, at: a.now(), then: put}
		return
	}
	put()
	st.ease = &stageEase{pane: came[0], at: a.now()}
}

func (a *App) stepEase(c *ui.Context, st *stageState) {
	if put := st.hold; put != nil && a.moveReady() {
		st.hold = nil
		put()
	}
	e := st.ease
	if e == nil {
		return
	}
	if a.now().Sub(e.at) >= moveTime {
		st.ease = nil
		if e.then != nil {
			e.then()
		}
	}
	c.Invalidate()
}

func (a *App) eased(st *stageState, t *Tree, ratio, gap float32) (float32, float32) {
	e := st.ease
	if e == nil {
		return ratio, gap
	}
	k := 1 - min(1, float32(a.now().Sub(e.at))/float32(moveTime))
	k = k * k
	if !e.out {
		k = 1 - k
	}
	switch e.pane {
	case t.A.Pane:
		return ratio * k, gap * k
	case t.B.Pane:
		return 1 - (1-ratio)*k, gap * k
	}
	return ratio, gap
}
