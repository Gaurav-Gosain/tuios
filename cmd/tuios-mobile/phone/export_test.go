package phone

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// What the tests outside the package reach.

func (a *App) May(machine string, rights ...string) bool       { return a.may(machine, rights...) }
func (a *App) AskSure(title, note, ok string, run func())      { a.askSure(title, note, ok, run) }
func (a *App) AskName(title, ok, value string, f func(string)) { a.askName(title, ok, value, f) }
func (a *App) Offer(machine, right string) {
	a.offerAccess(machine, appui.Grant{Missing: []string{right}})
}

func (a *App) OpenMachine(name string) {
	a.Open(Route{Kind: routeMachine, Machine: name, Title: name}, false)
}

func (a *App) OpenSession(machine, name string) {
	a.Open(Route{Kind: routeSession, Machine: machine, Session: name, Title: name}, false)
}

func (a *App) TailnetWarning(m Machine) string { return a.tailnetWarning(m) }

func (a *App) OpenPair() { a.showPair() }

func NextName(name string) string                    { return nextName(name) }
func RenamedKey(was, now string) func(string) string { return renamedKey(was, now) }

// RoutePane is the kind of the page of a pane, and the others of the changes.
const (
	RoutePane       = routePane
	RouteReview     = routeReview
	RouteCheckpoint = routeCheckpoint
	AskSettle       = askSettle
)

func (a *App) OpenChange(r Route, d *transcriptview.Diff, name string) { a.openChange(r, d, name) }

func PageComment(text string, port int, el PageElement) string {
	return pageCommentMessage(text, port, el)
}

func (a *App) Set(fn func(*Settings)) { a.setSettings(fn) }

// Pages are a page of each kind for an agent that asks something, and the
// first page of each main screen, with a word for each.
func Pages() map[string]func(*App) {
	at := func(k routeKind, label string) func(*App) {
		return func(a *App) {
			a.Open(Route{Kind: k, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code", Label: label}, false)
		}
	}
	return map[string]func(*App){
		"home": func(*App) {}, "projects": func(a *App) { a.SetTab(TabProjects) }, "terminal": func(a *App) { a.SetTab(TabTerminal) }, "more": func(a *App) { a.SetTab(TabMore) },
		"new": func(a *App) { a.newOpen.Set(true) }, "actions": at(routeActions, ""), "item": at(routeItem, "a1"), "talk": at(routeTalk, ""),
		"step": at(routeStep, ""), "pair": at(routePair, ""), "add": at(routeAdd, ""), "machine": at(routeMachine, ""), "session": at(routeSession, ""),
		"pane": at(routePane, ""), "files": at(routeFiles, "/home/me/src/web"), "transfers": at(routeTransfers, ""), "messages": at(routeThread, ""),
		"checkpoints": at(routeCheckpoints, ""), "changes": at(routeReview, ""), "tailscale": at(routeTailscale, ""), "settings": at(routeSettings, ""),
		"notifications": at(routeNotifications, ""), "live-card": at(routeLiveCard, ""), "shortcuts": at(routeShortcuts, ""), "board": at(routeBoard, ""),
	}
}

// ChatHeight is the height that the conversation which shows has.
func (a *App) ChatHeight() float32 { return a.talkHere().list.Size().Peek().Height }

// KeyboardMoves changes the inset at the bottom to that of a keyboard in the
// steps of a real one. step runs after each frame.
func KeyboardMoves(tt *ui.Tester, from ui.Insets, to float32, step func(high float32)) {
	const steps = 15
	for i := range steps {
		high := from.Bottom + (to-from.Bottom)*float32(i+1)/steps
		tt.SetInsets(from.Top, from.Right, high, from.Left)
		tt.Advance(17 * time.Millisecond)
		step(high)
	}
	for range 24 {
		tt.Advance(50 * time.Millisecond)
		step(to)
	}
}
