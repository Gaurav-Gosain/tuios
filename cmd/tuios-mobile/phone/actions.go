//go:build mygo0

package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	actionNextWindow   = "next_window"
	actionPrevWindow   = "prev_window"
	actionNextSession  = "next_session"
	actionPrevSession  = "prev_session"
	actionInbox        = "gui_inbox"
	actionCopyMode     = "copy_mode"
	actionFontBigger   = "gui_font_bigger"
	actionFontSmaller  = "gui_font_smaller"
	actionInboxAllow   = "inbox_allow"
	actionInboxDismiss = "inbox_dismiss"
	actionRefresh      = "refresh"
	actionAttention    = "prefix_next_attention"
	actionCopy         = "gui_copy"
	actionPaste        = "gui_paste"
	actionFontReset    = "gui_font_reset"
	actionSettings     = "open_settings"
	actionKeyBar       = "gui_toggle_keybar"
)

// Gesture names, as appui names them.
const (
	GestureSwipeLeft  = appui.GestureSwipeLeft
	GestureSwipeRight = appui.GestureSwipeRight
)

func (a *App) gesture(g string) string {
	return appui.GestureAction(appui.DefaultGestures, appui.ScopeInbox, g)
}

func (a *App) paneGesture(r Route, g string) {
	id := appui.GestureAction(appui.DefaultGestures, appui.ScopePane, g)
	if t := a.top(); t != nil && t.Kind == routeSession && r.Kind == routePane {
		if a.lay.Panes != 1 && (id == actionNextWindow || id == actionPrevWindow) {
			return
		}
		r = *t
	}
	a.runAction(r, id)
}

func (a *App) runAction(r Route, id string) {
	if r.Kind == routeSession && a.stageFocus != nil && (id == actionCopy || id == actionPaste || id == actionCopyMode) {
		r = *a.stageFocus
	}
	switch id {
	case "":
	case actionInbox:
		a.SetTab(TabInbox)
	case actionRefresh:
		go a.B.Refresh()
	case actionFontBigger:
		a.scaleText(1.12)
	case actionFontSmaller:
		a.scaleText(1 / 1.12)
	case actionFontReset:
		a.fontScale = 1
	case actionCopyMode, actionCopy:
		if p := a.panes[r.key()]; p != nil {
			a.copySelection(p)
		}
	case actionPaste:
		if p := a.panes[r.key()]; p != nil && a.clip != nil {
			if txt := a.clip(); txt != "" {
				pasteText(p, txt)
			}
		}
	case actionSettings:
		a.SetTab(TabSettings)
	case actionKeyBar:
		a.barFlip = !a.barFlip
	case actionAttention:
		inbox := BuildInbox(a.snap.Machines, "")
		if inbox.Decision != nil {
			a.OpenItem(*inbox.Decision)
		} else {
			a.Toast("No agent needs you.")
		}
	case actionNextWindow, actionPrevWindow:
		a.stepWindow(r, id == actionNextWindow)
	case actionNextSession, actionPrevSession:
		a.stepSession(r, id == actionNextSession)
	}
	a.redraw()
}

func (a *App) scaleText(by float32) {
	a.fontScale = min(max(a.fontScale*by, 0.5), 2.5)
	if abs(a.fontScale-1) < 0.01 {
		a.fontScale = 1
	}
}

func (a *App) copySelection(p Pane) {
	t := p.Term()
	if !t.HasSelection() {
		a.Toast("Long press a word, then drag to choose text.")
		return
	}
	if a.Hooks.Copy != nil {
		a.Hooks.Copy(t.SelectedText())
	}
	t.ClearSelection()
	a.Toast("Copied.")
}

func (a *App) stepWindow(r Route, next bool) {
	window := r.Window
	if r.Kind == routeSession && a.stageFocus != nil {
		window = a.stageFocus.Window
	}
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session)
		if err != nil || len(ws) < 2 {
			return
		}
		i := slices.IndexFunc(ws, func(w windowRow) bool { return w.ID == window })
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
	go func() {
		ws, err := a.windowsOf(r.Machine, sess)
		if err != nil || len(ws) == 0 {
			return
		}
		a.replaceRoute(r, Route{Kind: r.Kind, Machine: r.Machine, Session: sess, Window: ws[0].ID, Title: windowTitle(ws[0]), Harness: ws[0].Agent})
	}()
}

func (a *App) replaceRoute(r, n Route) {
	a.pending <- func() {
		for i := range a.stack {
			if a.stack[i].key() == r.key() && a.stack[i].Kind == r.Kind {
				a.stack[i] = n
				a.focusTerm = n.key()
			}
		}
	}
	a.redraw()
}
