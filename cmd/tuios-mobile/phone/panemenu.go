package phone

import (
	"math"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func menuLook(m *ui.Menu) {
	m.Style(s.Radius(18), s.Padding(6), s.MinWidth(248), s.Background(tone.Sheet), s.BorderWidth(1), s.BorderColor(tone.Line2),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 130 * time.Millisecond}, Opacity: true, Pose: true, Flip: true}), s.Enter(s.Opacity(0), s.Y(-6)), s.Exit(s.Opacity(0)))
	m.ItemStyle(s.MinHeight(46), s.Padding(5, 14), s.Radius(12), s.Font(UIFont), s.FontSize(ui.Untrack(textSize(font.Name))))
}

func percent(v float32) string { return itoa(int(math.Round(float64(v)*100))) + "%" }

func (a *App) terminalItems(m *ui.Menu, r Route) {
	p, v := a.openOf(r), a.viewIn(r)
	if p == nil || v == nil {
		return
	}
	m.Item("Paste").Disabled(a.viewOnly(r.Machine)).OnClick(func() { a.runAction(r, actionPaste) })
	m.Item("Copy the selection").Disabled(!p.Term().HasSelection()).OnClick(func() { a.copySelection(p) })
	if link := v.link; link != "" && p.Term().HasSelection() {
		m.Item("Open the link").OnClick(func() { v.c.OpenURL(link) })
	}
	m.Item("Find in pane").OnClick(func() { a.openFind(r) })
	m.Separator()
	a.agentItems(m, r)
	m.Submenu("Text size", func(m *ui.Menu) {
		scale := a.term.scale.Peek()
		m.Item("Larger text").OnClick(func() { a.runAction(r, actionFontBigger) })
		m.Item("Smaller text").OnClick(func() { a.runAction(r, actionFontSmaller) })
		m.Item("Automatic text size").Checked(scale == 1).OnClick(func() { a.runAction(r, actionFontReset) })
	}).Trailing(percent(a.term.scale.Peek() * v.ps.grown))
	fits := a.fits(r.key())
	m.Item("Resize pane to fit this device").Checked(fits).OnClick(func() { a.fitPane(r, !fits) })
	if !a.viewOnly(r.Machine) {
		m.Item("Key bar").Checked(ui.Untrack(a.keyBarShown)).OnClick(a.flipKeyBar)
	}
}

func (a *App) agentItems(m *ui.Menu, r Route) {
	ag, _ := a.agentOf(r.Machine, r.Session, r.Window)
	to := func(kind routeKind) func() {
		return func() {
			a.Open(Route{Kind: kind, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}, false)
		}
	}
	if ag != nil && ag.Harness != "" {
		m.Item("Conversation").OnClick(func() { a.openTalkOf(r, ag.Harness) })
		m.Item("Changes").OnClick(to(routeReview))
		m.Item("Checkpoints").OnClick(to(routeCheckpoints))
	}
	m.Item("Messages").OnClick(to(routeThread))
	if l := a.term.last; l != nil && l.key() != r.key() {
		m.Item("Last pane: " + a.paneName(*l)).OnClick(func() { a.goToLastPane(r) })
	}
	if n := a.nextNeed(r); n != nil {
		m.Item("Next agent that needs you").OnClick(func() {
			a.Open(Route{Kind: routePane, Machine: n.Machine, Session: n.Session(), Window: n.Window(), Title: n.Name(), Harness: n.Harness()}, true)
		})
	}
	m.Separator()
}

func (a *App) openTalkOf(r Route, harness string) {
	to := Route{Kind: routeTalk, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}
	past := a.routers[a.tab.Peek()].History()
	if n := len(past); n > 1 {
		if b, ok := a.routeAt(past[n-2]); ok && b.Kind == routeTalk && b.key() == r.key() {
			a.back()
			return
		}
	}
	a.Open(to, false)
}

func (a *App) fitPane(r Route, on bool) {
	if !a.may(r.Machine, "write") {
		return
	}
	a.used()
	a.change(func() { a.term.resize[r.key()] = on })
}
