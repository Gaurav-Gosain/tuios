package phone

import (
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// Tab is a main screen.
type Tab int

// The main screens, in the order of the navigation.
const (
	TabHome Tab = iota
	TabProjects
	TabTerminal
	TabMore
	tabCount
	noTab Tab = -1
)

var tabs = [tabCount]struct{ icon, label string }{
	TabHome:     {"house", "Home"},
	TabProjects: {"folder", "Projects"},
	TabTerminal: {"terminal", "Terminal"},
	TabMore:     {"ellipsis", "More"},
}

// The pages of More that no older screen had.
const (
	routeActions routeKind = iota + 100
	// routeItem shows a question, a message or an error itself. Label is the
	// id of its item, empty for an agent that stopped.
	routeItem
	routeSettings
	routeNotifications
	routeLiveCard
	routeBoard
	routeFiles
	routeTransfers
	// routeFile is a file of a machine. Label is its path, as it is the path
	// of a folder for routeFiles.
	routeFile
	routeShortcuts
	// routeStep is a step of a conversation in full. Label is its key.
	routeStep
	routeOutbox
)

// full reports whether the page takes the whole screen of a phone, without the
// tabs.
func (r Route) full() bool {
	switch r.Kind {
	case routePane, routeSession, routeTalk, routeThread, routeFile, routeStep, routeReview, routeCheckpoint, routePreviewPage:
		return true
	case routeFiles:
		return r.Machine != ""
	}
	return false
}

// path is where the routers keep r. Two routes to one thing have one path.
func (a *App) path(r Route) string {
	id := r
	id.Title, id.Harness = "", ""
	for i, p := range a.places {
		p.Title, p.Harness = "", ""
		if p == id {
			a.places[i] = r
			return "/at/" + strconv.Itoa(i)
		}
	}
	a.places = append(a.places, r)
	return "/at/" + strconv.Itoa(len(a.places)-1)
}

func (a *App) routeAt(path string) (Route, bool) {
	id, ok := strings.CutPrefix(path, "/at/")
	if !ok {
		return Route{}, false
	}
	i, err := strconv.Atoi(id)
	if err != nil || i < 0 || i >= len(a.places) {
		return Route{}, false
	}
	return a.places[i], true
}

// top is the page over the current main screen, if there is one. A binding
// that calls it follows it.
func (a *App) top() (Route, bool) { return a.routeAt(a.routers[a.tab.Get()].Path()) }

// peekTop is top for a handler.
func (a *App) peekTop() (Route, bool) {
	path := ui.Untrack(a.routers[a.tab.Peek()].Path)
	return a.routeAt(path)
}

func (a *App) beginNavigation() uint64 {
	turn := a.navSeq.Add(1)
	if a.wantAsk != nil {
		a.change(func() { a.wantAsk = nil })
	}
	return turn
}

// Open shows a page over the main screen in use. With replace it takes the
// place of the page shown now, as a list beside its page does.
func (a *App) Open(r Route, replace bool) {
	a.beginNavigation()
	a.showPage(r, replace)
}

func (a *App) showPage(r Route, replace bool) {
	a.used()
	a.swiped.Set("")
	rt := a.routers[a.tab.Peek()]
	to := a.path(r)
	switch now := ui.Untrack(rt.Path); {
	case now == to:
	case replace && now != "/":
		rt.Replace(to)
	default:
		rt.Push(to)
	}
	a.look()
}

// SetTab shows a main screen as the person left it. The tab in use goes back to
// its first page.
func (a *App) SetTab(t Tab) {
	a.beginNavigation()
	a.swiped.Set("")
	if t == a.tab.Peek() {
		if rt := a.routers[t]; ui.Untrack(rt.CanGoBack) {
			rt.Reset("/")
		}
	}
	a.visited[t].Set(true)
	a.tab.Set(t)
	a.look()
}

// start shows a main screen with only r over it, so that Back goes to the main
// screen.
func (a *App) start(t Tab, r Route) {
	a.swiped.Set("")
	a.visited[t].Set(true)
	a.tab.Set(t)
	rt := a.routers[t]
	rt.Reset("/")
	rt.Push(a.path(r))
	a.look()
}

// back goes to the page before, or to Home. It reports whether there was
// somewhere to go.
func (a *App) back() bool {
	a.flight.Set(head{})
	t := a.tab.Peek()
	switch rt := a.routers[t]; {
	case ui.Untrack(rt.CanGoBack):
		rt.Back()
	case t != TabHome:
		a.SetTab(TabHome)
	case a.wantAsk != nil:
		a.beginNavigation()
	default:
		return false
	}
	a.look()
	return true
}

// page builds a page. A new kind of page goes here, before anything leads to
// it: TestEveryRouteHasAPage fails for a way to a page that is not here.
func (a *App) page(r Route) {
	switch r.Kind {
	case routeActions:
		a.actionsPage()
	case routeItem:
		a.itemPage(r)
	case routeTalk:
		ui.DynamicOn(textScale(), func(float32) { a.talkPage(r) })
	case routeOutbox:
		a.outboxPage()
	case routeStep:
		a.stepPage(r)
	case routePair:
		a.pairPage()
	case routeAdd:
		a.addPage()
	case routeMachine:
		a.machinePage(r)
	case routeSession, routePane:
		a.session(r, a.tab.Peek(), false)
	case routeFiles:
		a.filesPage(r)
	case routeFile:
		a.filePage(r)
	case routeTransfers:
		a.transfersPage(r)
	case routeThread:
		a.messagesPage(r)
	case routeCheckpoints:
		a.checkpointsPage(r)
	case routeReview, routeCheckpoint:
		a.changesPage(r)
	case routePreview:
		a.previewPage(r)
	case routePreviewPage:
		a.webPage(r)
	case routeTailscale:
		a.tailscalePage()
	case routeSettings:
		a.settings()
	case routeNotifications:
		a.notifications()
	case routeLiveCard:
		a.liveCardPage()
	case routeShortcuts:
		a.shortcutsPage()
	case routeBoard:
		a.boardPage()
	}
}
