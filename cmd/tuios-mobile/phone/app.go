// Package phone is the tuios phone app's screens: the Inbox with its
// decision card and approve sheet, agents and their panes, sessions,
// machines, settings and pairing, laid out by window size class
// (internal/appui) to design v2. It reads and acts through a Backend, so
// the same screens run on a phone, in tests and in frame renders.
package phone

import (
	"crypto/rand"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// Tab is a top level screen.
type Tab int

// The tabs, in the order of the navigation.
const (
	TabInbox Tab = iota
	TabAgents
	TabSessions
	TabMachines
	TabSettings
)

var tabs = []struct {
	tab         Tab
	icon, label string
}{
	{TabInbox, "inbox", "Inbox"},
	{TabAgents, "bot", "Agents"},
	{TabSessions, "layers", "Sessions"},
	{TabMachines, "server", "Machines"},
	{TabSettings, "settings-2", "Settings"},
}

type routeKind int

const (
	routePane routeKind = iota
	routeSession
	routeThread
	routePair
	routeAdd
	routeMachine
	routeCheckpoints
	routeCheckpoint
	routeTalk
	routeReview
	routeWorkers
	routePreview
	routePreviewPage
)

// Route is a screen on the stack over a tab.
type Route struct {
	Kind                     routeKind
	Machine, Session, Window string
	Title, Harness           string
	// N and Label name a checkpoint, for routeCheckpoint, and the port and
	// the name of a web server, for routePreviewPage. N is 0 for
	// routeReview, the changes as they are now.
	N     int
	Label string
}

func (r Route) key() string { return r.Machine + "\x00" + r.Session + "\x00" + r.Window }

func (a *App) focusedPane(r Route) (Route, bool) {
	if r.Kind != routeSession || r.Window == "" || a.lay.Panes != 1 {
		return Route{}, false
	}
	p := Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: a.titles[r.key()]}
	if ag, _ := a.agentOf(r.Machine, r.Session, r.Window); ag != nil {
		p.Harness = ag.Harness
		if p.Title == "" {
			p.Title = ag.Name
		}
	}
	if p.Title == "" {
		p.Title = r.Window
	}
	return p, true
}

// Appearance is the person's choice of light or dark.
type Appearance int

// The appearances.
const (
	AppearanceSystem Appearance = iota
	AppearanceDark
	AppearanceLight
)

// KeyBarMode says when the key bar shows.
type KeyBarMode int

// The key bar modes.
const (
	// KeyBarAuto shows the bar only without a hardware keyboard.
	KeyBarAuto KeyBarMode = iota
	// KeyBarAlways shows it with a keyboard too.
	KeyBarAlways
)

// Settings are what the Settings screen changes.
type Settings struct {
	Appearance Appearance
	KeyBar     KeyBarMode
	// FitPanes gives each pane on the screen the size of its room there,
	// while the person uses this device.
	FitPanes      bool
	Notifications bool
	// NotifyAsked is set once the app asked the system to let it show
	// notifications. It asks only once.
	NotifyAsked bool
	// PushClosed registers the phone for pushes with each computer, through
	// a UnifiedPush app, so that notifications come also while the app is
	// closed.
	PushClosed bool

	DisabledShortcuts map[string]bool
	// KeyOrder is the order of the keys of the key bar, as BarKey.Entry
	// names them. Nil is the order of the app.
	KeyOrder []string `json:",omitempty"`
}

// Hooks are what the screens need from the device.
type Hooks struct {
	Pick    func(limit int) ([][]byte, error)
	Dictate func() (string, error)
	// Scan shows the camera looking for a QR code, and calls found with
	// each code it reads. Nil when there is no camera.
	Scan func(c *ui.Context, found func(code string)) ui.Element
	// ScanDone stops the camera when the pairing screen goes.
	ScanDone func()
	// Camera says whether Scan can show the camera. Nil is CameraOn.
	Camera func() CameraState
	// AskCamera asks the system to let the app use the camera.
	AskCamera func()
	// CameraSettings opens the settings of the app on the device.
	CameraSettings func()
	// SaveSettings keeps the settings.
	SaveSettings func(Settings)
	// Copy puts text on the clipboard.
	Copy func(text string)
	// Version is the app's version.
	Version string
	// AskNotify asks the system to let the app show notifications. The app
	// calls it once, when the person first turns notifications on or adds a
	// computer, so that the system's dialog never shows as the app goes to
	// the background or comes back.
	AskNotify func()
	// NotifyBlocked reports whether the system does not let the app show
	// notifications.
	NotifyBlocked func() bool
	// NotifySettings opens the system's settings of the app's notifications.
	NotifySettings func()
	// Looked runs on the main thread after the requests on the screen
	// change (see OnScreen).
	Looked func()
	// LoadHolds and SaveHolds keep the holds of approvals while the app is
	// not running, so that an ended hold still says why (see Ended) after
	// the app starts again.
	LoadHolds func() []byte
	SaveHolds func([]byte)
	// Keep writes a small file of the app's by name before it returns, and
	// Kept reads it back. The app keeps unsent messages and drafts there.
	Keep func(name string, data []byte) error
	Kept func(name string) []byte
	// PushStatus says how the pushes of PushClosed come, or why they do
	// not. Nil on a device without push.
	PushStatus func() string
	// AskWeb asks a port of a machine for a page through the app's link, and
	// OpenPage shows the page in the app. They reach only the loopback of the
	// machine. Without them the app has no Preview.
	AskWeb   func(machine string, port int) (WebAnswer, error)
	OpenPage func(machine string, port int) (PreviewPage, error)
	// AskAccess asks the person at a machine to give this device a right on
	// it, and returns the answer so far: open while the question waits,
	// allowed or refused.
	AskAccess func(machine, access string) (string, error)
}

// App is the phone app's screens.
type App struct {
	B     Backend
	Hooks Hooks
	Set   Settings
	// SystemDark is the system's appearance.
	SystemDark bool
	// Now is the clock, for ages; nil is time.Now.
	Now func() time.Time

	tab           Tab
	stack         []Route
	sheet         *Row
	restore       *restoreAsk
	filter        string
	query         string
	searching     bool
	focusSearch   bool
	drafts        map[string]*string
	media         map[string]*promptMedia
	panes         map[string]Pane
	fitPane       map[string]bool
	lookPanes     map[string]bool
	usedAt        time.Time
	bar           []termview.BarKey
	tray          keyTray
	zoomIn        func()
	barSig        string
	barAgain      bool
	arrows        arrowDrag
	modTap        termview.Mods
	modAt         time.Time
	prefixes      map[string]prefixSet
	barFlip       bool
	barNeed       bool
	clip          func() string
	toast         string
	toastAt       time.Time
	sidebarHidden bool
	shortFor      string
	riskyArm      string
	find          *findState
	ask           *askState
	menu          string
	menuDrawn     uint64
	fielded       bool
	holdKey       string
	holdAt        time.Time
	held          bool
	grown         float32
	talks         map[string]*talk
	reports       map[paneID]AgentList
	roster        workerCache
	lastTalk      *Route
	prose         *markdown.Options
	proseDark     bool
	listGen       int
	left          leftPane
	orderList     ui.ListState
	starts        map[string]*starts
	bare          bool
	leaving, gone string
	leavingAt     time.Time
	move          *paneMove
	fade          *paneFade
	shown         shownTerm
	still         bool
	easing        bool
	covered       bool
	spaces        map[string]int
	sessionIDs    map[string]map[string]string
	queuedText    map[string]string
	snoozePick    string
	undo          *undoOffer
	dismissed     map[string]int64
	comment       *commentEditor
	commentKey    string
	savedTalks    []savedTalk
	talksDirty    bool

	out        *outbox
	keptDrafts map[string]string
	draftsAt   time.Time
	draftsDue  bool
	draftAsk   map[string]string
	flying     map[string]string
	sendAfter  map[string]time.Time
	queueGen   int
	asks       map[string]*askView
	surfaces   map[string]*askSurface

	notes   map[string]reviewNotes
	reviews map[string]*reviewState
	jump    *reviewState
	preview *previewState

	want     *wanted
	judging  []string
	judged   atomic.Pointer[[]string]
	litRows  map[string]bool
	swipe    rowSwipe
	litPanes map[string]bool
	inView   map[string]bool

	pair pairState
	add  addState

	invalidate                  atomic.Pointer[func()]
	pending                     chan func()
	stageKeys                   []string
	stageFocus                  *Route
	termFocus, lastTerm         string
	frame, typeAt               uint64
	focusTerm, typing, typeNext string
	kbShown, kbHeld, termDrawn  bool
	flush                       bool
	scanDrawn                   bool
	snap                        Snapshot
	lay                         appui.Layout
	st                          *Style
	fontScale                   float32
	holds                       map[string]hold
	titles                      map[string]string
	curPane                     *Route
	lastPane                    *Route
	link                        paneLink
}

type paneLink struct {
	key, url string
}

// New is the app over b.
func New(b Backend, h Hooks, s Settings) *App {
	RegisterFonts()
	a := &App{media: map[string]*promptMedia{}, B: b, Hooks: h, Set: s, drafts: map[string]*string{}, panes: map[string]Pane{}, titles: map[string]string{}, queuedText: map[string]string{},
		draftAsk: map[string]string{}, flying: map[string]string{}, sendAfter: map[string]time.Time{}, asks: map[string]*askView{}, surfaces: map[string]*askSurface{},
		litRows: map[string]bool{}, litPanes: map[string]bool{}, inView: map[string]bool{}, prefixes: map[string]prefixSet{}, fitPane: map[string]bool{}, lookPanes: map[string]bool{},
		spaces: map[string]int{}, starts: map[string]*starts{}, sessionIDs: map[string]map[string]string{},
		notes: map[string]reviewNotes{}, reviews: map[string]*reviewState{},
		bar: termview.DefaultBar([]termview.BarAction{{Action: "gui_inbox", Label: "Inbox"}}), fontScale: 1, grown: 1, pending: make(chan func(), 64)}
	a.loadKept()
	return a
}

// KeepUnsent keeps a message that something outside the screens could not
// send, such as a reply to a notification. The Inbox shows it with why. It is
// safe on any goroutine.
func (a *App) KeepUnsent(r Row, text, why string) error {
	err := a.out.add(Unsent{ID: "phone-" + rand.Text(), Machine: r.Machine, Session: r.Session(), Window: r.Window(), Title: r.Name(), Harness: r.Harness(),
		Text: text, At: time.Now().UnixNano(), State: sendRefused, Why: why, Mail: r.Harness() == ""})
	a.redraw()
	return err
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Style is the style the app draws with now.
func (a *App) Style() *Style {
	dark := a.SystemDark
	switch a.Set.Appearance {
	case AppearanceDark:
		dark = true
	case AppearanceLight:
		dark = false
	}
	if a.st == nil || a.st.Dark != dark {
		a.st = NewStyle(dark)
	}
	return a.st
}

// Open shows a route over the current tab, as the only route on compact
// screens' stack when replace is set.
func (a *App) Open(r Route, replace bool) {
	a.used()
	if r.Kind == routePane {
		if a.curPane != nil && a.curPane.key() != r.key() {
			prev := *a.curPane
			a.lastPane = &prev
		}
		a.curPane = &r
	}
	if replace {
		a.stack = a.stack[:0]
	}
	if n := len(a.stack); n > 0 && a.stack[n-1].key() == r.key() && a.stack[n-1].Kind == r.Kind {
		return
	}
	a.stack = append(a.stack, r)
}

// Back leaves the route on top. It reports whether there was one.
func (a *App) Back() bool {
	if a.menu != "" {
		a.menu = ""
		return true
	}
	if a.comment != nil {
		a.comment = nil
		return true
	}
	if a.tray.kind != trayShut && a.ask == nil && a.sheet == nil {
		a.tray = keyTray{}
		return true
	}
	if a.ask != nil {
		a.ask = nil
		return true
	}
	if a.sheet != nil {
		a.sheet = nil
		return true
	}
	if a.restore != nil {
		a.restore = nil
		return true
	}
	if a.jump != nil {
		a.jump = nil
		return true
	}
	if a.previewBack() {
		return true
	}
	if a.sidebarHidden {
		a.sidebarHidden = false
		return true
	}
	if a.searching && len(a.stack) == 0 && (a.tab == TabInbox || a.tab == TabAgents) {
		a.endSearch()
		return true
	}
	if top := a.top(); top != nil {
		if _, ok := a.focusedPane(*top); ok {
			top.Window = ""
			return true
		}
	}
	if len(a.stack) == 0 {
		if a.tab != TabInbox {
			a.tab = TabInbox
			return true
		}
		return false
	}
	a.stack = a.stack[:len(a.stack)-1]
	return true
}

// SetTab shows a tab, with its stack emptied.
func (a *App) SetTab(t Tab) {
	if t != a.tab {
		a.endSearch()
	}
	a.tab, a.stack, a.sheet = t, nil, nil
}

// Search shows the Inbox with its search open and q in it.
func (a *App) Search(q string) {
	a.tab, a.stack, a.sheet = TabInbox, nil, nil
	a.searching, a.query = true, q
}

// OpenItem opens the approve sheet of an Inbox row.
func (a *App) OpenItem(r Row) {
	a.tab = TabInbox
	a.review(r)
}

func (a *App) review(r Row) {
	a.toast = ""
	a.sheet, a.riskyArm, a.snoozePick = &r, "", ""
}

// Toast shows a short line at the bottom for a few seconds. It is safe on
// any goroutine: the line goes through a.pending, so only View writes it.
func (a *App) Toast(s string) {
	a.pending <- func() { a.toast, a.toastAt = s, a.now() }
	a.redraw()
}

// OpenLink takes a tuios://pair link the system opened the app with, as
// from the system camera: it shows the pairing screen and pairs.
func (a *App) OpenLink(link string) {
	a.pending <- func() {
		a.tab = TabMachines
		a.stack = []Route{{Kind: routePair}}
		if !a.pair.busy {
			a.startPair(link, "")
		}
	}
	a.redraw()
}

// Redraw asks for a new frame. It is safe on any goroutine.
func (a *App) Redraw() { a.redraw() }

// Settings are the settings in use.
func (a *App) Settings() Settings { return a.Set }

func (a *App) redraw() {
	if f := a.invalidate.Load(); f != nil {
		(*f)()
	}
}

func (a *App) draft(key string) *string {
	d := a.drafts[key]
	if d == nil {
		d = new(string)
		a.drafts[key] = d
	}
	return d
}

func (a *App) top() *Route {
	if n := len(a.stack); n > 0 {
		return &a.stack[n-1]
	}
	return nil
}

func (a *App) window(w, h float32) appui.Window {
	return appui.Window{W: w, H: h, Hinge: a.snap.Fold.Hinge, Separating: a.snap.Fold.Separating,
		Posture: a.snap.Fold.Posture, Keyboard: a.snap.Keyboard, Pointer: a.snap.Pointer}
}

// View draws the app. Give it to ui.View.
func (a *App) View(c *ui.Context) {
	a.SystemDark = c.Theme().Dark
	invalidate := c.Invalidate
	a.invalidate.Store(&invalidate)
	a.clip = c.ReadClipboard
	for drained := false; !drained; {
		select {
		case fn := <-a.pending:
			fn()
		default:
			drained = true
		}
	}
	a.snap = a.B.Snapshot()
	a.reports, a.bare = nil, false
	a.followSessions()
	a.still = c.Preferences().ReduceMotion
	a.leaveClosed()
	a.stepMove(c)
	a.rememberWorkers()
	a.syncTalks()
	lastFocus := a.stageFocus
	a.holdTerm()
	if a.typeNext != "" {
		if a.frame > a.typeAt {
			a.typing, a.typeNext = a.typeNext, ""
		} else {
			c.Invalidate()
		}
	}
	a.stageFocus, a.termFocus, a.termDrawn, a.easing = nil, "", false, false
	_, _, bottom, _ := c.SafeArea()
	a.kbShown = bottom >= keyboardAtLeast
	a.noteHolds()
	clear(a.litRows)
	clear(a.litPanes)
	clear(a.inView)
	defer a.lookedAt()
	if a.sheet != nil {
		if r, ok := a.liveRow(*a.sheet); ok {
			a.sheet = &r
		} else if m := a.machineOf(a.sheet.Machine); m == nil || m.Up() {
			if a.askOf(*a.sheet).flying == "" {
				a.toast, a.toastAt = "This question is closed.", a.now()
			}
			a.sheet = nil
		}
	}
	a.dropAsks()
	a.dropReviews()
	a.rescueDrafts()
	a.pump(c)
	defer a.keepDrafts(c)
	defer a.closeUnused()
	defer a.letHiddenGo()
	defer a.dropPreview()
	scanned := a.scanDrawn
	a.scanDrawn = false
	defer func() {
		if scanned && !a.scanDrawn && a.Hooks.ScanDone != nil {
			a.Hooks.ScanDone()
		}
	}()
	s := a.Style()
	c.SetTheme(s.Theme())
	w, h := c.Size()
	was := a.lay
	a.lay = appui.LayoutFor(a.window(w, h))
	a.keepFocus(was, lastFocus)
	a.openWanted(c)
	a.hideForShort()
	if a.lay.KeyBar != a.barNeed {
		a.barNeed, a.barFlip = a.lay.KeyBar, false
	}
	a.chords(c)
	a.commentKey = ""
	if a.tab != TabInbox || len(a.stack) > 0 || a.searching || a.sheet != nil || a.ask != nil || a.restore != nil || a.jump != nil || a.menu != "" {
		c.OnWindowShortcut(0, ui.KeyBack, func() { a.Back() })
	}
	ui.Column(c).Fill().Background(s.Ground).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown {
			a.used()
		}
	}).Children(func() {
		switch {
		case a.lay.Regions == 1 && a.lay.Nav == appui.NavTabs:
			a.compact(c, s)
		case a.snap.Fold.Posture == appui.Tabletop && !a.lay.First.Empty():
			a.tabletop(c, s)
		default:
			a.regions(c, s)
		}
	})
	if a.menu != "" && a.menuDrawn != a.frame {
		a.menu = ""
	}
	if e := a.comment; e != nil {
		if a.commentKey != e.route.key() {
			a.comment = nil
		} else {
			a.commentSheet(c, s, e)
		}
	}
	if a.sheet != nil {
		a.approveSheet(c, s, *a.sheet)
	}
	if a.ask != nil {
		a.askSheet(c, s)
	}
	if a.jump != nil {
		a.jumpSheet(c, s, a.jump)
	}
	if a.restore != nil {
		a.restoreSheet(c, s, *a.restore)
	}
	a.toastView(c, s)
	if a.termFocus == "" && !a.covers() && a.typing != "" && (a.typing == a.focusTerm || !a.termDrawn && a.typing == a.lastTerm) {
		takeText(ui.Box(c).Width(0).Height(0).TextCaret(ui.Rect{})).Focus()
	}
}

func takeText(box ui.Element) ui.Element {
	return box.HandleInput(func(ui.InputEvent) bool { return false }).Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

func (a *App) compact(c *ui.Context, s *Style) {
	if r := a.top(); r != nil {
		a.route(c, s, *r, true)
		return
	}
	_, _, bottom, _ := c.SafeArea()
	tabs := bottom < keyboardAtLeast
	room := float32(0)
	if tabs {
		room = capsuleBottom + capsuleHeight + capsuleGap
	}
	ui.Box(c).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Fill().Padding(0, 0, room, 0).Children(func() { a.tabScreen(c, s, true) })
		if tabs {
			clear := s.Ground
			clear.A = 0
			ui.Box(c.Key("fade")).Absolute().Left(0).Right(0).Bottom(room).Height(24).Gradient(clear, s.Ground, 180)
			a.capsule(c, s)
		}
	})
}

const (
	capsuleHeight = 60
	capsuleBottom = 16
	capsuleGap    = 8
)

const keyboardAtLeast = 120

const tabletopRoom = appui.KeyBarHeight + 68

func (a *App) canHideSidebar() bool {
	t := a.top()
	return a.lay.Regions > 1 && a.lay.First.Empty() && t != nil && (t.Kind == routePane || t.Kind == routeSession)
}

func (a *App) hideForShort() {
	key := ""
	if a.canHideSidebar() && a.lay.Short {
		t := *a.top()
		if t.Kind == routeSession {
			t.Window = ""
		}
		key = t.key()
	}
	switch {
	case !a.canHideSidebar(), key == "" && a.shortFor != "":
		a.sidebarHidden = false
	case key != a.shortFor:
		a.sidebarHidden = true
	}
	a.shortFor = key
}

func (a *App) regions(c *ui.Context, s *Style) {
	l := a.lay
	hidden := a.sidebarHidden || a.tightTyping() && a.canHideSidebar()
	listW := l.List
	gap := float32(0)
	_, _, _, left := c.SafeArea()
	if !l.First.Empty() && l.First.W < a.window(c.Size()).W {
		listW = l.First.W - left - appui.RailWidth
		gap = l.Second.X - l.First.W
	}
	ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
		if !hidden {
			a.rail(c, s)
		}
		settings := a.tab == TabSettings && a.top() == nil && l.Second.Empty()
		if l.Regions == 1 || settings || a.reviewFills(c) {
			ui.Column(c.Key("one")).Grow(1).Basis(0).Children(func() {
				if r := a.top(); r != nil {
					a.route(c, s, *r, true)
				} else {
					a.tabScreen(c, s, false)
				}
			})
			return
		}
		if !hidden {
			ui.Column(c.Key("list")).Width(listW).Shrink(0).Children(func() { a.tabScreen(c, s, false) })
			if gap > 0 {
				ui.Box(c.Key("hinge")).Width(gap).Shrink(0)
			} else {
				ui.Box(c).Width(1).Background(s.Line).Shrink(0)
			}
		}
		ground := s.Pane
		if r := a.top(); hidden && r != nil && r.Kind == routePane {
			ground = s.Ground
		}
		ui.Column(c.Key("detail")).Grow(1).Basis(0).Background(ground).Children(func() {
			if r := a.top(); r != nil {
				a.route(c, s, *r, a.overTalk() || hidden && (r.Kind == routePane || l.Panes == 1))
			} else if r := a.shownTalk(); r != nil {
				a.route(c, s, *r, false)
			} else {
				a.emptyDetail(c, s)
			}
		})
	})
}

func (a *App) holdTerm() {
	a.frame++
	top := a.top()
	switch {
	case a.termFocus != "":
		a.lastTerm, a.kbHeld = a.termFocus, a.kbShown
	case top == nil || top.Kind != routeSession && top.Kind != routePane ||
		!strings.HasPrefix(a.lastTerm, Route{Machine: top.Machine, Session: top.Session}.key()):
		a.lastTerm = ""
	case !a.kbHeld:
		a.typing = ""
	}
	if a.typing != a.lastTerm && a.typing != a.focusTerm {
		a.typing = ""
	}
	covered := a.covers()
	if a.covered && !covered && a.typing != "" {
		a.focusTerm = a.typing
	}
	a.covered = covered
}

func (a *App) covers() bool { return a.menu != "" || a.ask != nil }

func (a *App) keepFocus(was appui.Layout, focus *Route) {
	top := a.top()
	if top == nil || focus == nil || top.Kind != routeSession || top.Window != "" {
		return
	}
	if was.Panes == 1 || a.lay.Panes != 1 || focus.Machine != top.Machine || focus.Session != top.Session {
		return
	}
	top.Window = focus.Window
}

func (a *App) tabletopOn() bool {
	return a.snap.Fold.Posture == appui.Tabletop && !a.lay.First.Empty()
}

func (a *App) tabletop(c *ui.Context, s *Style) {
	l := a.lay
	r := a.top()
	top, _, _, _ := c.SafeArea()
	ui.Row(c.Key("top")).Height(l.First.H - top).Shrink(0).AlignItems(ui.Stretch).Children(func() {
		a.rail(c, s)
		ui.Column(c.Key("one")).Grow(1).Basis(0).Children(func() {
			if r != nil {
				a.route(c, s, *r, true)
			} else {
				a.tabScreen(c, s, false)
			}
		})
	})
	ui.Box(c.Key("hinge")).Height(l.Second.Y - l.First.H).Shrink(0)
	bottom := ui.Column(c.Key("bottom")).Grow(1).Basis(0)
	_, _, kb, _ := c.SafeArea()
	typing := kb >= keyboardAtLeast
	short := typing && l.Second.H-kb < tabletopRoom
	if typing {
		bottom.Padding(0, 0, kb, 0).Justify(ui.End)
	}
	bottom.Children(func() {
		if f := a.stageFocus; r != nil && r.Kind == routeSession && f != nil && f.Machine == r.Machine && f.Session == r.Session {
			r = f
		}
		if r != nil && r.Kind == routePane {
			ag, it := a.agentOf(r.Machine, r.Session, r.Window)
			waits := heldItem(it)
			if !typing {
				ui.Box(c.Key("gap")).Height(12)
				if waits {
					a.floatingBar(c, s, Row{Machine: r.Machine, Agent: ag, Item: it, Since: it.Since, State: stateOf(ag)})
				}
			}
			if p := a.panes[r.key()]; p != nil && a.barFor(*r) && (!short || a.termFocus != "") {
				a.keyBar(c, s, p, *r, nil)
			}
			if !short || a.termFocus == "" {
				a.paneReply(c, s, *r)
			}
			if !waits && !typing {
				a.inboxActions(c, s, true)
			}
			return
		}
		a.inboxActions(c, s, false)
	})
}

func (a *App) tabScreen(c *ui.Context, s *Style, compact bool) {
	switch a.tab {
	case TabInbox:
		a.inbox(c, s, compact)
	case TabAgents:
		a.agents(c, s)
	case TabSessions:
		a.sessions(c, s, compact)
	case TabMachines:
		a.machines(c, s, compact)
	case TabSettings:
		a.settings(c, s, compact)
	}
}

func (a *App) route(c *ui.Context, s *Style, r Route, alone bool) {
	switch r.Kind {
	case routePane:
		a.paneScreen(c, s, r, alone)
	case routeSession:
		if p, ok := a.focusedPane(r); ok {
			a.paneScreen(c, s, p, alone)
			return
		}
		a.sessionScreen(c, s, r, alone)
	case routeThread:
		a.commentKey = r.key()
		a.threadScreen(c, s, r, alone)
	case routeWorkers:
		a.workerScreen(c, s, r)
	case routeTalk:
		a.commentKey = r.key()
		a.talkScreen(c, s, r, alone)
	case routePair:
		a.pairScreen(c, s, alone)
	case routeAdd:
		a.addScreen(c, s, alone)
	case routeMachine:
		a.machineScreen(c, s, r, alone)
	case routeCheckpoints:
		a.checkpointsScreen(c, s, r, alone)
	case routeCheckpoint, routeReview:
		a.reviewScreen(c, s, r, alone)
	case routePreview:
		a.previewScreen(c, s, r, alone)
	case routePreviewPage:
		a.pageScreen(c, s, r, alone)
	}
}

func (a *App) emptyDetail(c *ui.Context, s *Style) {
	hint, icon := "Choose an item in the Inbox.", "inbox"
	for _, t := range tabs {
		if t.tab == a.tab {
			icon = t.icon
		}
	}
	switch {
	case len(a.snap.Machines) == 0:
		hint, icon = "Pair a machine to get started.", "laptop"
	case a.tab == TabInbox && a.inboxNow(a.filter).blank():
		hint = "The item you choose opens here."
	case a.tab == TabAgents:
		hint = "Choose an agent or a terminal."
	case a.tab == TabSessions && a.top() != nil:
		hint = "This session has no panes."
	case a.tab == TabSessions:
		hint = "Choose a session."
	case a.tab == TabMachines:
		hint = "Choose a machine."
	case a.tab == TabSettings:
		hint = "Change settings on the left."
	}
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		ui.Box(c).Size(56, 56).Radius(18).Center().Background(s.Fill).Children(func() { Icon(c, icon, 24, s.Text3) })
		s.Txt(c, hint, fontHint, s.Text3).TextAlign(ui.Center).Wrap()
	})
}

func (a *App) capsule(c *ui.Context, s *Style) {
	inbox := a.inboxNow("")
	w, _ := c.Size()
	tabW := min(64, (w-38-4*float32(len(tabs)-1))/float32(len(tabs)))
	gap := float32(4)
	if tabW < 56 {
		gap = 0
		tabW = max(48, (w-22)/float32(len(tabs)))
	}
	labelSize := min(float32(11), (tabW-2)/4.95)
	ui.Row(c.Key("capsule")).Absolute().Bottom(capsuleBottom).LeftPercent(50).TranslatePercent(-50, 0).
		Height(capsuleHeight).Radius(capsuleHeight/2).Padding(6).Gap(gap).Background(s.Raised).
		Shadow(0, 12, 32, -8, ui.RGBA(0, 0, 0, shadowAlpha(s))).Border(1, s.Line).Children(func() {
		for _, t := range tabs {
			sel := a.tab == t.tab
			b := ui.ButtonBase(c.Key(t.label)).Column().Size(tabW, 48).Radius(24).Center().Gap(1).Label(t.label).Children(func() {
				clr := s.Text3
				if sel {
					clr = s.Text
				}
				Icon(c, t.icon, 20, clr)
				s.Txt(c, t.label, appui.Font{Size: labelSize, Line: 14, Weight: 500}, clr).SingleLine()
				if t.tab == TabInbox && inbox.Count() > 0 {
					ui.Box(c).Absolute().Top(4).Left(tabW/2+4).Size(10, 10).Radius(5).Background(s.Need).Border(2, s.Raised)
				}
			})
			if sel {
				b.Background(s.Fill2)
			}
			s.press(b)
			if b.Clicked() {
				a.SetTab(t.tab)
			}
		}
	})
}

func shadowAlpha(s *Style) float32 {
	if s.Dark {
		return 0.7
	}
	return 0.14
}

func (a *App) rail(c *ui.Context, s *Style) {
	labels := a.lay.Nav == appui.NavRailLabels
	inbox := a.inboxNow("")
	ui.Column(c.Key("rail")).Width(appui.RailWidth).Shrink(0).Padding(16, 0).Gap(8).AlignItems(ui.Center).Children(func() {
		for _, t := range tabs {
			sel := a.tab == t.tab
			b := ui.ButtonBase(c.Key(t.label)).Column().Width(72).MinHeight(48).Padding(4).Gap(4).AlignItems(ui.Center).Label(t.label).Children(func() {
				clr := s.Text3
				if sel {
					clr = s.Text
				}
				pill := ui.Box(c).Size(56, 32).Radius(16).Center().Children(func() {
					Icon(c, t.icon, 20, clr)
					if t.tab == TabInbox && inbox.Count() > 0 {
						ui.Box(c).Absolute().Top(2).Right(12).Size(9, 9).Radius(4.5).Background(s.Need).Border(2, s.Ground)
					}
				})
				if sel {
					pill.Background(s.Fill2)
				}
				if labels {
					s.Txt(c, t.label, appui.Font{Size: 12, Line: 16, Weight: 500}, clr)
				}
			})
			s.press(b)
			if b.Clicked() {
				a.SetTab(t.tab)
			}
		}
		if a.canHideSidebar() {
			ui.Box(c).Grow(1)
			if s.IconButton(c.Key("hide-sidebar"), "columns-2", "Hide sidebar", 48, false).Clicked() {
				a.sidebarHidden = true
				c.Invalidate()
			}
		}
	})
}

func (a *App) toastView(c *ui.Context, s *Style) {
	if a.toast == "" {
		if a.sheet == nil {
			a.undoView(c, s)
		}
		return
	}
	shown := max(4*time.Second, time.Duration(len(a.toast))*70*time.Millisecond)
	if a.now().Sub(a.toastAt) > shown {
		a.toast = ""
		return
	}
	c.After(shown)
	ui.Overlay(c, func() {
		w, h := c.Size()
		y := h - 140
		if t := a.top(); t != nil && t.Kind != routeMachine && !a.bare {
			top, _, _, _ := c.SafeArea()
			y = top + 76
			if t.Kind == routePane {
				y += 58
			}
		}
		ui.Box(c.Key("toast")).Absolute().Left(20).Top(y).Width(w - 40).Center().Children(func() {
			ui.Box(c).Padding(12, 18).Radius(22).Background(s.PrimBg).Children(func() {
				s.Txt(c, a.toast, s.Type.RowLine, s.PrimFg).Wrap()
			})
		})
	})
}

func (a *App) header(c *ui.Context, s *Style, title, sub string, alone bool, right func()) {
	ui.Row(c.Key("header")).Padding(12, 12, 12, 8).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		if alone {
			if s.IconButton(c.Key("back"), "chevron-left", "Back", 48, false).Clicked() {
				a.Back()
			}
		} else {
			ui.Box(c).Width(4)
		}
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			s.Txt(c, title, fontHeader, s.Text).SingleLine().Ellipsis("...")
			if sub != "" {
				s.Txt(c, sub, fontSubhead, s.Text2).SingleLine().Ellipsis("...")
			}
		})
		if right != nil {
			right()
		}
	})
}

func (a *App) screenTitle(c *ui.Context, s *Style, title string, right func()) {
	ui.Row(c.Key("title")).MinHeight(76).Padding(20, appui.PhoneMargin, 8, appui.PhoneMargin).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
		s.Txt(c, title, s.Type.Title, s.Text).LetterSpacing(-0.6).Grow(1)
		if right != nil {
			right()
		}
	})
}
