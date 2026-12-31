// Package phone is the tuios phone app's screens: Home, Projects, Terminal and
// More, and the pages over them, laid out by window size class
// (internal/appui) as designs/mobile-next/MAP.md says. It reads and acts
// through a Backend, so the same screens run on a phone, in tests and in frame
// renders.
//
// A view runs once. What it shows follows signals: read the app through
// App.on, change it in a handler through App.change, and from a goroutine
// through App.later.
package phone

import (
	"image"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// Hooks are what the screens need from the device.
type Hooks struct {
	Speech *Speech
	// Tailnet is the Tailscale node in the app. Nil hides it.
	Tailnet Tailnet
	Pick    func(limit int) ([][]byte, error)
	// Shoot takes a picture with the camera. It gives nothing when the person
	// goes back.
	Shoot func() ([]byte, error)
	// Clip says what the clipboard holds, without a look at the content, so
	// that the system asks nothing. Paste reads it.
	Clip    func() ClipKind
	Paste   func() ([][]byte, []files.Taken, error)
	Dictate func() (string, error)
	// SavePicture asks the person where this device keeps a picture, and
	// reports whether they chose a place. SharePicture gives it to another app.
	SavePicture  func(name string, data []byte) (saved bool, err error)
	SharePicture func(name string, data []byte) error
	// Scan shows the camera looking for a QR code, and calls found with
	// each code it reads. Nil when there is no camera.
	Scan func(found func(code string)) ui.Element
	// ScanDone stops the camera when the pairing screen goes.
	ScanDone func()
	// Camera says whether Scan can show the camera. Nil is CameraOn.
	Camera func() CameraState
	// AskCamera asks the system to let the app use the camera.
	AskCamera func()
	// CameraSettings opens the settings of the app on the device.
	CameraSettings func()
	// Feel plays what the hand feels. Nil on a device without haptics.
	Feel func(Feel)
	// KeepOn keeps the screen on, or lets the device turn it off again. Nil on a
	// device without a screen that locks by itself. LowBattery reports whether
	// the battery is low, or the device saves power.
	KeepOn     func(on bool)
	LowBattery func() bool
	// SaveSettings keeps the settings.
	SaveSettings func(Settings)
	// Copy puts text on the clipboard.
	Copy func(text string)
	// Version is the app's version.
	Version string
	// AskNotify asks the system to let the app show notifications. The app
	// calls it once, when the person first turns notifications on or adds a
	// machine, so that the system's dialog never shows as the app goes to
	// the background or comes back.
	AskNotify func()
	// NotifyBlocked reports whether the system does not let the app show
	// notifications.
	NotifyBlocked func() bool
	// NotifySettings opens the system's settings of the app's notifications.
	NotifySettings func()
	// LiveCard is set where the system can show the card of working agents.
	LiveCard bool
	// CardInWords says that the system draws the card itself, from its words.
	CardInWords bool
	// CardLowered reports whether the system shows the card as an ordinary
	// notification, and RaiseCard opens the settings that change it.
	CardLowered func() bool
	RaiseCard   func()
	// OneForm says that a notification has the same text on a locked and on
	// an open screen, so the rule for the locked screen is for both.
	OneForm bool
	// Looked runs on the main thread after the requests on the screen
	// change (see OnScreen).
	Looked func()
	// LoadHolds and SaveHolds keep the holds of approvals while the app is
	// not running, so that an ended hold still says why after the app starts
	// again.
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
	// Working keeps the app running while words go to a machine, also when the
	// person leaves the app. Call done at the end.
	Working func(words string) (done func())
	// Files is the files of the machines and of this device. Without it the
	// app has no pages of files.
	Files Files
	// DrawPicture reads a picture with the decoders of the system, for the
	// kinds that the app does not know. Nil leaves them without a picture.
	DrawPicture func(data []byte, maxPx int) (image.Image, error)
	// DrawPDF draws a page of a PDF, from 1, and says how many it has.
	DrawPDF func(data []byte, page, maxPx int) (image.Image, int, error)
	// CanOpen says that Files.OpenWith works on this device.
	CanOpen bool
	// KeepRunning keeps the app running until release while an answer is on
	// its way, on a system that stops an app out of sight at once.
	KeepRunning func(why string) (release func())
}

// App is the phone app's screens.
type App struct {
	speech   speechState
	eligible []Machine
	B        Backend
	Hooks    Hooks
	// Now is the clock, for ages; nil is time.Now.
	Now      func() time.Time
	workTime *workerClock

	set     atomic.Pointer[Settings]
	navSeq  atomic.Uint64
	pending chan func()
	post    atomic.Pointer[func(func())]
	due     atomic.Bool
	reads   int
	judged  atomic.Pointer[seen]

	ver         *ui.Signal[uint64]
	clock       *ui.Signal[int64]
	tab         *ui.Signal[Tab]
	leaving     *ui.Signal[Tab]
	visited     [tabCount]*ui.Signal[bool]
	routers     [tabCount]*ui.Router
	places      []Route
	newOpen     *ui.Signal[bool]
	homeOpen    *ui.Signal[bool]
	pickMachine *ui.Signal[bool]
	dialog      *ui.Signal[*dialog]
	pair        pairState
	add         addState
	reach       *ui.Memo[reach]
	wasLost     bool
	shortAsk    func() bool
	scale       func() float32
	width       func() float32
	note        *ui.Signal[notice]
	talkMenu    *ui.Signal[bool]
	noteN       int
	raised      *ui.Signal[*lift]
	menus       menuSheet
	swiped      *ui.Signal[string]
	flight      *ui.Signal[head]
	lamps       map[string]seenLamp
	landed      func()
	awake       awake
	touched     ui.Point
	felt        time.Time
	noteOff     func()
	noteUndo    func() error
	after       func(time.Duration, func()) func()
	lay         *ui.Memo[appui.Layout]
	side        *ui.Memo[bool]
	inbox       *ui.Memo[Inbox]
	folds       *ui.Memo[folds]
	teamsOpen   map[string]bool
	lit         map[string]int
	term        *terminals

	snap  Snapshot
	links map[string]link
	out   *outbox
	sends sends

	talks          map[string]*talk
	stopped        map[[3]string]int64
	attach         map[string]*attached
	pictures       talkPictures
	big            *ui.Signal[*bigPictures]
	bigNow         *ui.Signal[string]
	viewer         *bigState
	bigFrom        map[string]ui.Element
	talkUses       uint64
	savedTalks     []savedTalk
	talksDirty     bool
	talkSaveFailed bool
	markdown       *markdown.Options
	talkWarningAt  int
	drafts         map[string]*ui.Signal[string]
	draftTo        map[*ui.Signal[string]]recipient
	flying         map[string]string
	notes          map[string]reviewNotes
	reviews        map[string]*reviewState
	draftsOff      func()
	form           *newForm
	known          stages
	fs             *filing
	tasks          tasks
	seenAt         lastSeen
	asking
}

// New is the app over b.
func New(b Backend, h Hooks, set Settings) *App {
	_ = RegisterTextFonts()
	a := &App{B: b, Hooks: h, pending: make(chan func(), 64), lit: map[string]int{}, term: newTerminals(),
		ver: ui.NewSignal(uint64(0)), clock: ui.NewSignal(int64(0)), tab: ui.NewSignal(TabHome), leaving: ui.NewSignal(noTab), newOpen: ui.NewSignal(false), homeOpen: ui.NewSignal(false), pickMachine: ui.NewSignal(false), dialog: ui.NewSignal[*dialog](nil), note: ui.NewSignal(notice{}), raised: ui.NewSignal[*lift](nil), menus: newMenuSheet(), swiped: ui.NewSignal(""), flight: ui.NewSignal(head{}), big: ui.NewSignal[*bigPictures](nil), bigNow: ui.NewSignal(""), bigFrom: map[string]ui.Element{}, lamps: map[string]seenLamp{}}
	a.talkMenu = ui.NewSignal(false)
	a.set.Store(&set)
	if set.TerminalScale > 0 {
		a.setScale(set.TerminalScale)
	}
	a.pair.typed, a.pair.name = ui.NewSignal(""), ui.NewSignal("")
	a.add.addr, a.add.user = ui.NewSignal(""), ui.NewSignal("")
	a.fs = newFiling(a)
	for t := range a.routers {
		a.visited[t] = ui.NewSignal(Tab(t) == TabHome)
		a.routers[t] = ui.NewRouter("/")
		a.routers[t].BeforeNavigate = func(e ui.NavigationEvent) bool {
			if a.tab.Peek() == Tab(t) && (e.Kind == ui.NavigateBack || e.Kind == ui.NavigateForward) {
				a.beginNavigation()
			}
			return true
		}
	}
	a.asking = newAsking()
	a.loadUnsent()
	a.talks, a.attach = map[string]*talk{}, map[string]*attached{}
	a.tasks, a.teamsOpen = newTasks(), map[string]bool{}
	a.loadDrafts()
	a.tasks.text = a.draft(boardDraft)
	a.loadNotes()
	a.form = newFormOf(h)
	a.seenAt = loadSeen(h)
	a.links = map[string]link{}
	a.readSnapshot()
	return a
}

// View builds the window's content, once.
func (a *App) View() { a.view(true) }

func (a *App) view(warm bool) {
	c := ui.Current()
	c.SetThemes(themeOf(a.Settings().Grey, false), themeOf(a.Settings().Grey, true))
	ui.Watch(func() bool {
		a.on()
		return a.Settings().Grey
	}, func(grey, _ bool) { c.SetThemes(themeOf(grey, false), themeOf(grey, true)) })
	c.SetMenuPresentation(ui.PopoverMenus)
	post := c.Post
	pending := len(a.pending) != 0
	a.due.Store(true)
	a.post.Store(&post)
	a.after = c.After
	ui.Watch(a.tasks.text.Get, func(now, was string) {
		if now != was {
			a.keepDrafts()
		}
	})
	size := c.Size()
	a.scale, a.width = textScale(), func() float32 { return size.Get().Width }
	a.shortAsk = func() bool { return size.Get().Height < overRoom*a.scale() }
	a.side = ui.NewMemo(func() bool {
		w := size.Get()
		return a.scale() >= hugeText && w.Height < sideHeight && w.Width > oneColumn
	})
	a.lay = ui.NewMemo(func() appui.Layout {
		a.on()
		w := size.Get()
		if a.side.Get() {
			w.Width = min(w.Width, oneColumn)
		}
		f := a.snap.Fold
		layout := appui.LayoutFor(appui.Window{W: w.Width, H: w.Height, Hinge: f.Hinge, Separating: f.Separating, Posture: f.Posture, Keyboard: a.snap.Keyboard, Pointer: a.snap.Pointer})
		if a.terminalsOnly() && layout.Short && layout.First.Empty() {
			layout.Panes = 1
		}
		return layout
	})
	whole, at := Inbox{}, -1
	a.inbox = ui.NewMemoFunc(func() Inbox {
		a.on()
		if at != a.reads {
			whole, at = BuildInbox(a.snap.Machines, ""), a.reads
		}
		return whole.Without(a.hidden)
	}, func(x, y Inbox) bool { return reflect.DeepEqual(x, y) })
	a.folds = ui.NewMemoFunc(func() folds { a.on(); return foldTeams(a.inbox.Get(), a.teams()) }, folds.equal)
	a.reach = ui.NewMemo(a.reachNow)
	a.fs.start()
	a.first = a.firstAsk()
	ui.DynamicOn(a.screenMode, func(mode string) {
		if mode == "first" {
			safe := c.SafeArea()
			column(s.Height(s.Fill), s.Background(tone.Ground), s.PaddingTop(func() float32 { return safe.Get().Top }), s.PaddingBottom(func() float32 { return safe.Get().Bottom })).Children(a.chooseMode)
			return
		}
		a.chordsAnywhere()
		a.shell(warm)
	})
	a.beat(c)
	if pending || slices.ContainsFunc(a.eligible, func(m Machine) bool { return !m.Up() && !m.State.Up }) {
		c.Post(a.step)
	} else {
		afterFrame(func() { c.Post(a.step) })
	}
}

func (a *App) on() { a.ver.Get() }

func (a *App) change(fn func()) {
	fn()
	a.ver.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *App) later(fn func()) {
	a.pending <- fn
	a.redraw()
}

func (a *App) soon(fn func()) {
	if post := a.post.Load(); post != nil {
		(*post)(fn)
	}
}

// Redraw reads the backend again soon. It is safe on any goroutine, and many
// calls before the next frame are one.
func (a *App) Redraw() { a.redraw() }

func (a *App) redraw() {
	post := a.post.Load()
	if post == nil || a.due.Swap(true) {
		return
	}
	(*post)(a.step)
}

func (a *App) step() {
	a.due.Store(false)
	a.change(func() {
		a.readSnapshot()
		a.reads++
		a.countLinks()
		if !a.terminalsOnly() {
			a.syncTalks()
		}
		if a.terminalsOnly() && a.tab.Peek() == TabProjects {
			a.SetTab(TabHome)
		}
		a.followNames()
		a.followClosed()
		a.hideClosed()
		if !a.terminalsOnly() {
			defer a.tidy()
		}
		for {
			if !a.terminalsOnly() {
				a.advanceTalkWarning()
			}
			select {
			case fn := <-a.pending:
				fn()
			default:
				return
			}
		}
	})
	if !a.terminalsOnly() {
		a.pump()
		a.watchStarts()
		a.readTasks()
	}
	a.look()
}

func (a *App) beat(c *ui.Context) {
	var next func()
	still := false
	next = func() {
		if still = a.away.Peek(); still {
			return
		}
		now := a.now()
		a.clock.Set(now.Unix())
		wait := 15 * time.Second
		if slices.ContainsFunc(a.inbox.Peek().Working, func(r Row) bool { return now.Sub(time.Unix(0, r.Since)) < time.Hour }) {
			wait = time.Second
		}
		c.After(wait, next)
	}
	c.After(time.Second, next)
	ui.Watch(a.away.Get, func(away, _ bool) {
		if still && !away {
			next()
		}
	})
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Settings are the settings in use. It is safe on any goroutine.
func (a *App) Settings() Settings { return *a.set.Load() }

func (a *App) setSettings(fn func(*Settings)) {
	set := a.Settings()
	fn(&set)
	changed := set.OnlyTerminals != a.Settings().OnlyTerminals
	a.change(func() {
		a.set.Store(&set)
		if changed {
			a.beginNavigation()
			a.readSnapshot()
			a.reads++
			a.newOpen.Set(false)
			a.homeOpen.Set(false)
			a.note.Set(notice{})
			a.shutTray()
			a.dialog.Set(nil)
			a.menus.open.Set(false)
			a.talkMenu.Set(false)
			a.raised.Set(nil)
			a.leaving.Set(noTab)
			if a.tab.Peek() == TabProjects {
				a.SetTab(TabHome)
			}
		}
	})
	if changed {
		a.redraw()
	}
	if a.Hooks.SaveSettings != nil {
		a.Hooks.SaveSettings(set)
	}
}

func (a *App) machineOf(name string) *Machine { return a.snap.machine(name) }

func (a *App) wide() bool { return a.lay.Get().Nav != appui.NavTabs }

func (a *App) isWide() bool { return a.lay.Peek().Nav != appui.NavTabs }
