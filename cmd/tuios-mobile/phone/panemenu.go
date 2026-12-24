//go:build mygo0

package phone

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) paneMenu(c *ui.Context, r Route, p Pane, ag *dc.Agent, harness string, alone bool) menuSpec {
	over := func(k routeKind) func() {
		return func() {
			a.Open(Route{Kind: k, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: harness}, false)
		}
	}
	spec := menuSpec{title: r.Title}
	add := func(items ...menuItem) { spec.items = append(spec.items, items...) }
	add(a.clipTiles(c, r, p)...)
	if l := a.link; l.url != "" && l.key == r.key() && p.Term().HasSelection() {
		add(menuItem{icon: "external-link", label: "Open the link", run: func() { c.OpenURL(l.url) }})
	}
	if harness != "" {
		add(menuItem{icon: "message-square", label: "Conversation", run: func() { a.openTalkOf(r, harness) }})
	}
	add(menuItem{icon: "a-large-small", label: "Text size", stepper: &stepper{
		value: percent(a.fontScale * a.grown), auto: a.fontScale == 1, lessName: "Smaller text", moreName: "Larger text", resetName: "Automatic text size",
		less:  func() { a.runAction(r, actionFontSmaller) },
		more:  func() { a.runAction(r, actionFontBigger) },
		reset: func() { a.runAction(r, actionFontReset) },
	}})
	bar := "Show the key bar"
	if a.keyBarShown() {
		bar = "Hide the key bar"
	}
	add(a.fitItem(r))
	if !a.viewOnly(r.Machine) {
		add(menuItem{icon: "keyboard", label: bar, run: func() { a.runAction(r, actionKeyBar) }})
	}
	from := len(spec.items)
	if ag != nil {
		add(menuItem{icon: "file-pen", label: "Changes", run: over(routeReview)},
			menuItem{icon: "history", label: "Checkpoints", run: over(routeCheckpoints)})
	}
	add(menuItem{icon: "mail", label: "Messages", run: over(routeThread)})
	if a.canPreview() {
		add(menuItem{icon: "monitor", label: "Preview", run: over(routePreview)})
	}
	spec.items[from].gap = true
	from = len(spec.items)
	if l := a.lastPane; l != nil && l.key() != r.key() {
		last := *l
		add(menuItem{icon: "undo-2", label: "Last pane: " + last.Title, run: func() { a.openLastPane(last) }})
	}
	if n := a.nextNeed(r); n != nil {
		next := Route{Kind: routePane, Machine: n.Machine, Session: n.Session(), Window: n.Window(), Title: n.Name(), Harness: n.Harness()}
		add(menuItem{icon: "bell", label: "Next agent that needs you", run: func() { a.openInPlace(next) }})
	}
	if !alone {
		add(menuItem{icon: "chevron-left", label: a.backWords(), run: func() { a.menu = ""; a.leavePage() }})
	}
	if from < len(spec.items) {
		spec.items[from].gap = true
	}
	from = len(spec.items)
	add(menuItem{icon: "pencil", label: "Rename the pane", run: func() { a.renamePane(r, r.Title) }})
	add(menuItem{icon: "trash-2", label: "Close the pane", danger: true, run: func() { a.closePane(r, r.Title) }})
	spec.items[from].gap = true
	return spec
}

func (a *App) terminalMenu(c *ui.Context, r Route, p Pane) menuSpec {
	spec := menuSpec{title: r.Title, items: a.clipTiles(c, r, p)}
	if ag, _ := a.agentOf(r.Machine, r.Session, r.Window); ag != nil && ag.Harness != "" {
		spec.items = append(spec.items, menuItem{icon: "message-square", label: "Conversation", run: func() { a.openTalkOf(r, ag.Harness) }})
	}
	spec.items = append(spec.items, menuItem{icon: "mail", label: "Messages", run: func() {
		a.Open(Route{Kind: routeThread, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}, false)
	}}, a.fitItem(r))
	return spec
}

func (a *App) clipTiles(c *ui.Context, r Route, p Pane) []menuItem {
	return []menuItem{
		{icon: "clipboard-paste", label: "Paste", short: "Paste", tile: true, dim: a.viewOnly(r.Machine), run: func() {
			if a.may(r.Machine, "write") {
				a.pasteInto(c, p)
			}
		}},
		{icon: "copy", label: "Copy the selection", short: "Copy", tile: true, dim: !p.Term().HasSelection(), run: func() { a.copySelection(p) }},
		{icon: "search", label: "Find in pane", short: "Find", tile: true, run: func() { a.openFind(r) }},
	}
}

func (a *App) fitItem(r Route) menuItem {
	key := r.key()
	on := a.fits(key)
	it := menuItem{icon: "scaling", label: "Resize pane to fit this device", run: func() {
		if !a.may(r.Machine, "write") {
			return
		}
		a.used()
		a.fitPane[key] = !on
		a.redraw()
	}}
	if on {
		it.label = "Stop resizing the pane"
	}
	return it
}

func (a *App) backWords() string {
	if n := len(a.stack); n > 1 {
		switch a.stack[n-2].Kind {
		case routeTalk:
			return "Back to the conversation"
		case routeSession:
			return "Back to the session"
		}
	}
	switch a.tab {
	case TabInbox:
		return "Back to the Inbox"
	case TabAgents:
		return "Back to the agents"
	}
	return "Back to the sessions"
}
