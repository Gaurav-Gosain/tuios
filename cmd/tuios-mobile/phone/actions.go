package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	textStep = 1.12

	actionNextWindow  = "next_window"
	actionPrevWindow  = "prev_window"
	actionNextSession = "next_session"
	actionPrevSession = "prev_session"
	actionInbox       = "gui_inbox"
	actionCopyMode    = "copy_mode"
	actionFontBigger  = "gui_font_bigger"
	actionFontSmaller = "gui_font_smaller"
	actionRefresh     = "refresh"
	actionAttention   = "prefix_next_attention"
	actionCopy        = "gui_copy"
	actionPaste       = "gui_paste"
	actionFontReset   = "gui_font_reset"
	actionSettings    = "open_settings"
	actionKeyBar      = "gui_toggle_keybar"
	actionCommands    = "saved_commands"
	actionFind        = "find_in_pane"
	actionLast        = "last_pane"
)

func (a *App) paneGesture(r Route, g string) {
	a.runAction(r, appui.GestureAction(appui.DefaultGestures, appui.ScopePane, g))
}

func (a *App) runAction(r Route, id string) {
	switch id {
	case "":
	case actionInbox:
		if a.terminalsOnly() {
			a.routers[TabHome].Reset("/")
		}
		a.SetTab(TabHome)
	case actionRefresh:
		go a.B.Refresh()
	case actionFontBigger:
		a.setScale(a.term.scale.Peek() * textStep)
		a.saveScale()
	case actionFontSmaller:
		a.setScale(a.term.scale.Peek() / textStep)
		a.saveScale()
	case actionFontReset:
		a.setScale(1)
		a.saveScale()
	case actionCopyMode, actionCopy:
		if p := a.openOf(r); p != nil {
			a.copySelection(p)
		}
	case actionPaste:
		if p := a.openOf(r); p != nil && !a.viewOnly(r.Machine) {
			a.pasteInto(p)
		}
	case actionCommands:
		a.openCommands(r)
	case actionFind, "gui_find":
		a.openFind(r)
	case actionLast:
		a.goToLastPane(r)
	case actionSettings:
		a.Open(Route{Kind: routeSettings, Title: "Settings"}, false)
	case actionKeyBar:
		a.flipKeyBar()
	case actionAttention:
		if a.terminalsOnly() {
			return
		}
		if d := a.inbox.Peek().Decision; d != nil {
			a.Open(routeOf(*d), false)
			return
		}
		a.say("No agent needs you.", nil)
	case actionNextWindow, actionPrevWindow:
		if a.term.stage == nil || !a.term.stage(id) {
			a.stepWindow(r, id == actionNextWindow)
		}
	case actionNextSession, actionPrevSession:
		if a.term.stage == nil || !a.term.stage(id) {
			a.stepSession(r, id == actionNextSession)
		}
	}
}

func (a *App) stepWindow(r Route, next bool) {
	agents := a.agentsOn(r.Machine)
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session, agents)
		if err != nil || len(ws) < 2 {
			return
		}
		i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window })
		if next {
			i = (i + 1) % len(ws)
		} else {
			i = (i - 1 + len(ws)) % len(ws)
		}
		w := ws[i]
		a.replaceRoute(r, Route{Kind: r.Kind, Machine: r.Machine, Session: r.Session, Window: w.ID, Title: windowTitle(w), Harness: w.Agent})
	}()
}

func (a *App) stepSession(r Route, next bool) {
	var names []string
	for _, m := range a.snap.Machines {
		if m.Name != r.Machine {
			continue
		}
		for _, s := range m.State.Sessions {
			names = append(names, s.Name)
		}
	}
	if len(names) < 2 {
		return
	}
	i := slices.Index(names, r.Session)
	if next {
		i = (i + 1) % len(names)
	} else {
		i = (i - 1 + len(names)) % len(names)
	}
	sess := names[i]
	agents := a.agentsOn(r.Machine)
	go func() {
		ws, err := a.windowsOf(r.Machine, sess, agents)
		if err != nil || len(ws) == 0 {
			return
		}
		a.replaceRoute(r, Route{Kind: r.Kind, Machine: r.Machine, Session: sess, Window: ws[0].ID, Title: windowTitle(ws[0]), Harness: ws[0].Agent})
	}()
}

func (a *App) replaceRoute(r, n Route) {
	a.later(func() {
		if now, ok := a.peekTop(); ok && now.Kind == r.Kind && now.key() == r.key() {
			a.Open(n, true)
		}
	})
}
