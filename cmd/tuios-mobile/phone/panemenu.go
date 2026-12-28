package phone

import (
	"math"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func menuLook(m *ui.Menu) {
	m.Style(s.Radius(18), s.Padding(6), s.MinWidth(248), raisedStyle, grows())
	m.ItemStyle(s.MinHeight(46), s.Padding(5, 14), s.Radius(12), s.Font(UIFont), s.FontSize(ui.Untrack(textSize(font.Name)))).HighlightStyle(s.Background(tone.Fill2))
}

func percent(v float32) string { return itoa(int(math.Round(float64(v)*100))) + "%" }

// textRows are what a person does with the text of a pane.
func (a *App) textRows(r Route) []menuRow {
	p, v := a.openOf(r), a.viewIn(r)
	if p == nil || v == nil {
		return nil
	}
	return append(append([]menuRow{{icon: "clipboard-paste", name: "Paste", off: a.viewOnly(r.Machine), run: func() { a.runAction(r, actionPaste) }}}, a.chosenRows(r)...),
		menuRow{icon: "search", name: "Find in pane", run: func() { a.openFind(r) }})
}

// chosenRows are the rows for the text that is selected.
func (a *App) chosenRows(r Route) []menuRow {
	p, v := a.openOf(r), a.viewIn(r)
	if p == nil || v == nil || !p.Term().HasSelection() {
		return nil
	}
	out := []menuRow{{icon: "copy", name: "Copy the selection", run: func() { a.copySelection(p) }}}
	if link := v.link; link != "" {
		out = append(out, menuRow{icon: "external-link", name: "Open the link", run: func() { v.c.OpenURL(link) }})
	}
	return out
}

func (a *App) viewPage(r Route) menuPage {
	size := func() string {
		grown := float32(1)
		if v := a.viewIn(r); v != nil {
			grown = v.ps.grown
		}
		return percent(a.term.scale.Get() * grown)
	}
	c := menuPage{title: "View", line: a.paneName(r)}
	c.add(menuRow{icon: "a-large-small", name: "Text size", size: &sizeChoice{
		now: size, own: func() bool { return a.term.scale.Get() == 1 },
		larger: func() { a.runAction(r, actionFontBigger) }, less: func() { a.runAction(r, actionFontSmaller) }, reset: func() { a.runAction(r, actionFontReset) },
	}})
	fits := func() bool {
		a.on()
		return a.fits(r.key())
	}
	var rest []menuRow
	if !a.viewOnly(r.Machine) {
		rest = append(rest, menuRow{icon: "scaling", name: "Fit the pane to this device", on: fits, run: func() { a.fitPane(r, !ui.Untrack(fits)) }}, menuRow{icon: "keyboard", name: "Key bar", on: a.keyBarShown, run: a.flipKeyBar})
	}
	if len(rest) > 0 {
		c.add(rest...)
	}
	return c
}

func (a *App) agentLinks(r Route) []menuRow {
	ag, _ := a.agentOf(r.Machine, r.Session, r.Window)
	to := func(kind routeKind) func() {
		return func() {
			a.Open(Route{Kind: kind, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}, false)
		}
	}
	var out []menuRow
	if ag != nil && ag.Harness != "" {
		out = append(out, menuRow{icon: "message-square", name: "Conversation", run: func() { a.openTalkOf(r, ag.Harness) }},
			menuRow{icon: "file-pen", name: "Changes", run: to(routeReview)})
	} else {
		out = append(out, menuRow{icon: "mail", name: "Messages", run: to(routeThread)})
	}
	if a.canPreview() {
		out = append(out, menuRow{icon: "globe", name: "Preview", run: to(routePreview)})
	}
	if l := a.term.last; l != nil && l.key() != r.key() {
		out = append(out, menuRow{icon: "undo-2", name: "Last pane: " + a.paneName(*l), run: func() { a.goToLastPane(r) }})
	}
	if n := a.nextNeed(r); n != nil {
		out = append(out, menuRow{icon: "chevrons-right", name: "Next agent that needs you", run: func() {
			a.Open(Route{Kind: routePane, Machine: n.Machine, Session: n.Session(), Window: n.Window(), Title: n.Name(), Harness: n.Harness()}, true)
		}})
	}
	if ag != nil && ag.State == dc.AgentWorking && steers(ag) && !a.viewOnly(r.Machine) {
		out = append(out, menuRow{icon: "circle-stop", name: "Stop the work", danger: true, run: func() { a.stopWork(r) }})
	}
	return out
}

// openPaneMenu shows the sheet of the pane r.
func (a *App) openPaneMenu(r Route) {
	if page := a.term.page; page != nil {
		a.openMenu(func() menuPage { return page(r) })
	}
}

// paneActions is the row to the actions of the tray, in a menu without room for
// them.
const paneActions = "Pane actions"

// openMoreActions shows the actions of the pane r that the tray has no room for:
// the sheet of the pane, or the page of it with the actions.
func (a *App) openMoreActions(r Route) {
	page := a.term.page
	if page == nil {
		return
	}
	for _, group := range page(r).groups {
		if i := slices.IndexFunc(group, func(x menuRow) bool { return x.name == paneActions }); i >= 0 {
			a.menus.show([]func() menuPage{func() menuPage { return page(r) }, group[i].step})
			a.menus.open.Set(true)
			return
		}
	}
	a.openPaneMenu(r)
}

// pressMenu is the menu of a long press on a pane.
func (a *App) pressMenu(r Route) menuPage {
	var c menuPage
	c.add(a.textRows(r)...)
	if page := a.term.page; page != nil && a.sheets() {
		c.add(menuRow{icon: "ellipsis", name: "More", run: func() { a.openPaneMenu(r) }})
		return c
	}
	c.add(a.agentLinks(r)...)
	c.add(menuRow{icon: "a-large-small", name: "View", value: ui.Untrack(a.viewPage(r).groups[0][0].size.now), step: func() menuPage { return a.viewPage(r) }})
	return c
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
