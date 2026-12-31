package phone

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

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

const (
	RoutePane       = routePane
	RouteReview     = routeReview
	RouteCheckpoint = routeCheckpoint
	RouteOutbox     = routeOutbox
	AskSettle       = askSettle
)

func (a *App) OpenChange(r Route, d *transcriptview.Diff, name string) { a.openChange(r, d, name) }

func PageComment(text string, port int, el PageElement) string {
	return pageCommentMessage(text, port, el)
}

func (a *App) Set(fn func(*Settings)) { a.setSettings(fn) }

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

func (a *App) OpenFolds() {
	t := a.talkHere()
	a.change(func() {
		for range 3 {
			for key := range t.at {
				if t.opens == nil || !t.opens[key] {
					t.open[key] = true
				}
			}
			t.folds++
			t.turns(false, false)
		}
	})
}

func (a *App) Reading() bool { return a.talkHere().reading.Peek() }

func (a *App) ChatHeight() float32 {
	t := a.talkHere()
	if t == nil || t.list == nil {
		return 0
	}
	return t.list.Size().Peek().Height - t.bars.head.Peek() - t.bars.foot.Peek() + clearOfEdge
}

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

func (a *App) PicturesHere() int {
	n := 0
	for _, p := range a.pictures {
		if p.bitmap != nil {
			n++
		}
	}
	return n
}

func (a *App) DropPictures() {
	for _, p := range a.pictures {
		p.bitmap, p.failed = nil, true
	}
}

func (a *App) ShowPictures() {
	list := a.talkPicturesOf(a.talkHere())
	a.showPicture(list, list[0].id)
}

func (a *App) BigPicture() (ui.Rect, float32) {
	v := a.viewer
	if v == nil {
		return ui.Rect{}, 0
	}
	in := ui.Untrack(v.stage.Bounds)
	size := ui.Untrack(func() ui.Size { return v.sizeOf(&v.list[v.at.Peek()], ui.Size{Width: in.W, Height: in.H}) })
	k := v.zoom.k.Peek()
	if el, ok := a.bigFrom[v.list[v.at.Peek()].id]; ok {
		g := v.grown.Peek()
		k *= g + (1-g)*ui.Untrack(el.Bounds).W/size.Width
	}
	return ui.Rect{X: in.X + (in.W-size.Width)/2, Y: in.Y + (in.H-size.Height)/2, W: size.Width, H: size.Height}, k
}

func (a *App) ReviewReady(r Route) bool {
	st := a.reviews[reviewKey(r)]
	return st != nil && a.reviewFaceOf(st) != reviewReads
}

// LoadPage waits for the first pane list or transcript from the in-memory backend.
// A reply always posts to the window, including an empty list or an error.
func (a *App) LoadPage(tt *ui.Tester, open func()) {
	posted := make(chan struct{}, 1)
	post := a.post.Load()
	notify := func(fn func()) {
		(*post)(fn)
		select {
		case posted <- struct{}{}:
		default:
		}
	}
	a.post.Store(&notify)
	defer a.post.Store(post)
	open()
	for a.loadingPage() {
		<-posted
		tt.Frame()
	}
}

func (a *App) loadingPage() bool {
	if t := a.talkHere(); t != nil && t.busy && !t.conv.Loaded() {
		return true
	}
	for _, st := range a.known.all {
		if st.busy && !st.loaded {
			return true
		}
	}
	return false
}

func (a *App) SavingLayout() bool {
	for _, st := range a.known.all {
		if len(st.pending) != 0 {
			return true
		}
	}
	return false
}
