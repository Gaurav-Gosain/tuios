package phone

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	panelEdge   = 8
	panelTop    = 4
	panelUnder  = 6
	panelCorner = 22
	keysInRow   = 7
	keyLeast    = 29
	keyNamed    = 48
	keyRoomy    = 56
	keySide     = 3
	stopApart   = 6
	keySmall    = 10.5
	keyCorner   = 16
	keyGrows    = 1.25
	pageDot     = 5
	dotRoom     = 8
	lockWithin  = 400 * time.Millisecond
	arrowStep   = 55 * time.Millisecond
	holdWait    = 400 * time.Millisecond
)

type keyBar struct {
	keys     []termview.BarKey
	pick     *ui.Signal[barPick]
	tray     *ui.Signal[tray]
	lift     *ui.Signal[trayLift]
	room     *ui.Signal[barSize]
	prefixes map[string]prefixSet
	modTap   termview.Mods
	modAt    time.Time
}

type barPick int

const (
	barByNeed barPick = iota
	barShown
	barHidden
)

type barSize struct{ keys, tray float32 }

func (a *App) keysRoom() float32 {
	n := a.term.bar.room.Get()
	return n.keys + n.tray
}

func newKeyBar() keyBar {
	return keyBar{
		keys: phoneKeys(), prefixes: map[string]prefixSet{},
		pick: ui.NewSignal(barByNeed), tray: ui.NewSignal(trayShut), lift: ui.NewSignal(trayLift{}), room: ui.NewSignal(barSize{}),
	}
}

var firstKeys = []string{"send:esc", "send:tab", "modifier:ctrl", "send:left", "send:up", "send:down", "send:right"}

func phoneKeys() []termview.BarKey {
	return inOrder(termview.DefaultBar([]termview.BarAction{{Action: actionInbox, Label: "Inbox"}}), firstKeys)
}

func inOrder(keys []termview.BarKey, order []string) []termview.BarKey {
	place := func(k termview.BarKey) int {
		if i := slices.Index(order, k.Entry); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(keys, func(x, y termview.BarKey) int { return place(x) - place(y) })
	return keys
}

func (a *App) flipKeyBar() {
	pick := barShown
	if ui.Untrack(a.keyBarShown) {
		pick = barHidden
	}
	a.term.bar.pick.Set(pick)
}

// keyBarShown says that the keys are on the screen. A tablet has them with its
// keyboard: without one, the room is for the panes.
func (a *App) keyBarShown() bool {
	if pick := a.term.bar.pick.Get(); pick != barByNeed {
		return pick == barShown
	}
	return a.Settings().KeyBar == KeyBarAlways || a.lay.Get().KeyBar && (!a.wide() || a.keyboardUp() || a.halfFolded())
}

func (a *App) barFor(r Route) bool { return a.keyBarShown() && !a.viewOnly(r.Machine) }

func (a *App) tightTyping() bool { return a.keyboardUp() && a.lay.Get().Short }

type barAt struct {
	Route
	on bool
}

type barView struct {
	a    *App
	at   *ui.Memo[barAt]
	win  ui.Reader[ui.Size]
	safe ui.Reader[ui.Insets]
	size ui.Reader[ui.Size]
	box  *ui.Memo[trayBox]
	grow func() float32
	// shows is the open tray, and while the panel goes down the one that was open.
	shows *ui.Signal[trayBox]
	scale func() float32
	page  *ui.Signal[int]
	pages *ui.Memo[keyPages]

	actionsFor tray
	actions    []barAction
}

func (a *App) paneKeys(of func() (Route, bool)) {
	at := ui.NewMemo(func() barAt {
		a.on()
		r, ok := of()
		return barAt{r, ok && a.barFor(r)}
	})
	ui.Watch(func() bool { return a.lay.Get().KeyBar }, func(now, was bool) {
		if now != was {
			a.term.bar.pick.Set(barByNeed)
		}
	})
	ui.Show(func() bool { return at.Get().on }, func() { a.keyBar(at) })
	ui.Watch(func() bool { return at.Get().on && a.halfFolded() && !a.keyboardUp() }, func(now, was bool) {
		switch {
		case now:
			a.term.bar.tray.Set(trayActions)
		case was:
			a.shutTray()
		}
	})
}

// keyBar is one panel at the lower edge of the pane: the keys, and over them the
// open tray. The panel gets higher with the tray, and nothing else moves.
func (a *App) keyBar(at *ui.Memo[barAt]) {
	c := ui.Current()
	b := &barView{a: a, at: at, win: c.Size(), safe: c.SafeArea(), scale: textScale(), page: ui.NewSignal(0)}
	ui.OnCleanup(a.shutTray)
	ui.Watch(func() string { return at.Get().key() }, func(now, was string) {
		if now != was && was != "" {
			a.shutTray()
		}
	})
	column(s.NoShrink(true), s.Position(s.Relative), s.Background(b.ground), s.Padding(func() s.Edges {
		return s.Edges{Top: panelTop, Right: panelEdge, Bottom: panelUnder, Left: panelEdge}
	})).KeepFocus().Children(func() {
		ui.Show(func() bool { return !a.wide() }, func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(s.Percent(100)), s.Height(func() s.Length { return s.Px(b.safe.Get().Bottom) }), s.Background(b.ground))
		})
		panel := ui.Box().PassThrough(true)
		keys := row(s.NoShrink(true), s.PaddingX(panelTop))
		b.size = keys.Size()
		b.pages = ui.NewMemo(b.paged)
		keys.Style(s.MinHeight(func() float32 {
			if singleLineInput() {
				return touch + b.dotRoom()
			}
			return appui.KeyBarHeight + b.dotRoom()
		}), s.PaddingBottom(b.dotRoom))
		b.box = ui.NewMemo(func() trayBox { return b.plan(a.term.bar.tray.Get()) })
		b.grow = ui.AnimateTo(func() float32 { return b.box.Get().h }, overSpring).Get
		panel.Style(s.Position(s.Absolute), s.Left(panelEdge), s.Right(panelEdge), s.Bottom(panelUnder), s.Top(func() float32 { return panelTop - b.grow() }), s.Radius(panelCorner), raisedStyle)
		b.shows = ui.NewSignal(ui.Untrack(b.box.Get))
		ui.Watch(b.box.Get, func(n, _ trayBox) {
			if n.kind != kindShut {
				b.shows.Set(n)
			}
		})
		ui.Show(func() bool { return a.term.bar.tray.Get() != trayShut }, b.openTray)
		ui.Show(func() bool { return a.term.bar.tray.Get() != trayShut || b.grow() > 1 }, b.trayFace)
		ui.Watch(func() float32 { return b.size.Get().Height + panelTop + panelUnder }, func(h, _ float32) { b.takes(func(n *barSize) { n.keys = h }) })
		ui.OnCleanup(func() { b.takes(func(n *barSize) { n.keys = 0 }) })
		keys.Children(b.parts)
		ui.DynamicOn(func() int { return b.pages.Get().count }, b.dots)
	})
}

func (b *barView) takes(set func(*barSize)) {
	n := b.a.term.bar.room.Peek()
	set(&n)
	b.a.term.bar.room.Set(n)
}

func (b *barView) route() Route { return b.at.Peek().Route }

// ground is the color around the panel. On a phone the sheet of the pane goes on
// to the edge of the screen.
func (b *barView) ground() s.Color {
	if b.a.wide() {
		return tone.Ground
	}
	return tone.Pane
}

// roomy says that the keys of the app have room for their names.
func (b *barView) roomy() bool { return !singleLineInput() && b.keyWidth() >= keyNamed }

func (b *barView) health() paneHealth {
	b.a.on()
	if p := b.a.openOf(b.at.Get().Route); p != nil {
		return p.state.Get()
	}
	return paneHealth{}
}

func (b *barView) agent() *dc.Agent {
	b.a.on()
	r := b.at.Get()
	ag, _ := b.a.agentOf(r.Machine, r.Session, r.Window)
	return ag
}

func (b *barView) steers() bool {
	return steers(b.agent())
}

// barKeys are the keys in order. The keys of an agent go after the first page of
// a shell, so that no other key moves. While the agent works, Stop has the last
// place of that page, one touch away, and Mode is the first key of the next.
func (b *barView) barKeys() []termview.BarKey {
	b.a.on()
	keys := b.a.barOrder()
	if !b.steers() {
		return keys
	}
	own := []termview.BarKey{{Entry: modeEntry}}
	if ag := b.agent(); ag != nil && ag.State == dc.AgentWorking {
		own = slices.Insert(own, 0, termview.BarKey{Entry: stopEntry})
	}
	return slices.Insert(keys, min(keysInRow, len(keys)), own...)
}

type keyPages struct {
	per, count int
	entries    string
}

// pagesFor puts all keys on whole pages, so that no key is cut. The key of the
// actions and the key of the keyboard stay beside each page.
func pagesFor(n int, width float32) (per, count int) {
	per = max(keysInRow, int(width/keyRoomy)-2)
	count = (n + per - 1) / per
	if count > 1 {
		if more := (n + count - 2) / (count - 1); width/float32(more+2) >= keyLeast {
			per, count = more, count-1
		}
	}
	return min(per, n), count
}

// room is the width for the keys. On a phone it is known before the first
// picture, so that no picture has an empty bar.
func (b *barView) room() float32 {
	w := b.size.Get().Width
	if w == 0 && !b.a.wide() {
		w = b.win.Get().Width - 2*panelEdge
	}
	return w - 2*panelTop - b.pendingWidth()
}

func (b *barView) keyWidth() float32 {
	n := b.pages.Get()
	if n.per == 0 {
		return touch
	}
	return min(b.room()/float32(n.per+2), keyRoomy)
}

// keyLeast is the least width of a key. On a phone the keys are as narrow as
// those of its keyboard, so that the arrows stand on one page.
func (b *barView) keyLeast() float32 {
	w := b.keyWidth()
	if w >= touch {
		return touch
	}
	return w * 0.8
}

func (b *barView) paged() keyPages {
	var names []string
	for _, k := range b.barKeys() {
		names = append(names, k.Entry)
	}
	if b.room() <= 0 || len(names) == 0 {
		return keyPages{}
	}
	per, count := pagesFor(len(names), b.room())
	return keyPages{per, count, strings.Join(names, " ")}
}

func (b *barView) pendingWidth() float32 {
	if singleLineInput() && b.health().late > 0 {
		return 116
	}
	return 0
}

func (b *barView) parts() {
	ui.DynamicOn(func() *paneView {
		if b.pendingWidth() > 0 {
			return b.a.viewIn(b.at.Get().Route)
		}
		return nil
	}, func(v *paneView) {
		if v != nil {
			v.pendingButton(true).Style(s.Width(b.pendingWidth))
		}
	})
	ui.Box().Style(columnStyle, s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(touch), s.Position(s.Relative)).Children(func() {
		ui.DynamicOn(b.pages.Get, func(n keyPages) {
			if n.per == 0 {
				return
			}
			keys := ui.Untrack(b.barKeys)
			page := func(i int) {
				size := b.fits(keys[i*n.per : min((i+1)*n.per, len(keys))])
				row(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					for j := i * n.per; j < (i+1)*n.per; j++ {
						if j < len(keys) {
							b.key(keys[j], size)
							continue
						}
						ui.Box().Style(s.Grow(1), s.MinWidth(b.keyLeast))
					}
				})
			}
			if n.count == 1 {
				page(0)
				return
			}
			withMark(mobile.PageView(b.page, n.count, page), MarkPages)
		})
	})
	b.actionsKey()
	b.keyboardKey()
}

// dotRoom is the room under the keys for the dots.
func (b *barView) dotRoom() float32 {
	if b.pages.Get().count > 1 {
		return dotRoom
	}
	return 0
}

// dots say that the keys have more pages. They stand under the middle of the
// panel, clear of the keys.
func (b *barView) dots(count int) {
	if count < 2 {
		return
	}
	row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(panelUnder+5), s.Justify(s.Center), s.Gap(pageDot+1)).PassThrough(true).AccessHidden(true).Children(func() {
		for i := range count {
			ui.Box().Style(s.Size(s.Px(pageDot)), s.Radius(pageDot/2), ui.Animate(colorMove), s.Background(func() s.Color {
				if min(b.page.Get(), count-1) == i {
					return tone.Text2
				}
				return tone.Fill2
			}))
		}
	})
}

func barEntry(k termview.BarKey) string { return k.Entry }

const (
	stopEntry = "agent:stop"
	modeEntry = "agent:mode"
)

var keyNames = map[string]string{
	modeEntry: "Mode", stopEntry: "Stop", actionInbox: "Inbox", "send:ctrl+c": "^C", "send:esc": "Esc", "send:tab": "Tab", "modifier:ctrl": "Ctrl", "modifier:alt": "Alt",
	"send:left": "Left", "send:up": "Up", "send:down": "Down", "send:right": "Right",
	"send:home": "Home", "send:end": "End", "send:pgup": "PgUp", "send:pgdown": "PgDn",
}

func barLabel(k termview.BarKey) string { return cmp.Or(keyNames[k.Entry], k.Label) }

// extraKey is a key that goes with a key of the bar. note says more than words,
// which stand under the key.
type extraKey struct {
	words, note string
	keys        []string
}

func extra(words, note string, keys ...string) extraKey { return extraKey{words, note, keys} }

func (k extraKey) chord() string {
	var out []string
	for _, name := range k.keys {
		out = append(out, chordName(name))
	}
	return strings.Join(out, " ")
}

// moreKeys are the keys that a long press on a key of the bar gives.
var moreKeys = map[string][]extraKey{
	"send:esc": {extra("Go back", "Two times, to go back in a conversation", "esc", "esc")},
	"send:tab": {extra("Go back", "Go back, or change the mode of an agent", "shift+tab")},
	"modifier:ctrl": {
		extra("Stop", "Stop the program", "ctrl+c"), extra("End the input", "", "ctrl+d"), extra("Pause", "Pause the program", "ctrl+z"),
		extra("Clear", "Clear the screen", "ctrl+l"), extra("Search", "Search old commands", "ctrl+r"), extra("Line start", "Go to the start of the line", "ctrl+a"),
		extra("Line end", "Go to the end of the line", "ctrl+e"), extra("Delete word", "Delete the word before", "ctrl+w"), extra("Delete line", "Delete the line", "ctrl+u"),
	},
	"modifier:alt": {
		extra("New line", "Start a new line", "alt+enter"), extra("Word back", "Go back one word", "alt+b"),
		extra("Word on", "Go forward one word", "alt+f"), extra("Delete word", "Delete the next word", "alt+d"),
	},
	"send:ctrl+c": {extra("End the input", "", "ctrl+d"), extra("Pause", "Pause the program", "ctrl+z"), extra("Force stop", "Force the program to stop", "ctrl+\\")},
}

func (b *barView) moreOf(el ui.Element, entry string) {
	if len(moreKeys[entry]) == 0 {
		return
	}
	post := ui.Current().Post
	el.ContextMenu(func(*ui.Menu) { post(func() { b.open(tray{kindKeys, entry}) }) })
}

var keyFont = appui.Font{Size: font.Line.Size, Line: font.Line.Line, Weight: font.Button.Weight}

// face is a key: a name or an icon on the panel, without a box of its own. One
// that is on has a quiet ground and the accent.
func (b *barView) face(label string, on func() bool, fn, body func()) ui.Element {
	return b.look(tap(label, fn), on, body)
}

func (b *barView) look(key ui.Element, on func() bool, body func()) ui.Element {
	return key.KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(7), s.Grow(1), s.Basis(s.Auto), s.NoShrink(true), s.MinWidth(b.keyLeast), s.PaddingX(keySide), s.MinHeight(touch), s.Radius(keyCorner), pressStyle, s.Background(func() s.Color {
		if on() {
			return tone.Fill2
		}
		return s.Transparent
	})).Children(body)
}

func keyInk(on func() bool) func() s.Color {
	return func() s.Color {
		if on() {
			return tone.Accent
		}
		return tone.Text
	}
}

// keySize is the size of the names of the keys. It follows the text of the
// device as far as a key has room, as the keys of the keyboard below do.
func (b *barView) keySize() float32 {
	return min(keyFont.Size*min(b.scale(), keyGrows), b.keyWidth()*0.41)
}

// signs are the keys that show an icon.
var signs = map[string]string{
	stopEntry: "circle-stop", actionInbox: "inbox",
	"send:left": "arrow-left", "send:up": "arrow-up", "send:down": "arrow-down", "send:right": "arrow-right",
}

// fits is the size of the names on the page with keys, so that each name and
// each key is whole.
func (b *barView) fits(keys []termview.BarKey) func() float32 {
	return ui.NewMemo(func() float32 {
		size, room := b.keySize(), b.keyWidth()*float32(b.pages.Get().per)
		for ; size > keySmall; size -= 0.5 {
			need := float32(0)
			for _, k := range keys {
				wide := b.signSize()
				if signs[k.Entry] == "" {
					wide = ui.ShapeText(barLabel(k), s.Of(s.Font(UIFont), s.FontSize(size), s.FontWeight(keyFont.Weight)), 0).Width
				}
				if k.Entry == stopEntry {
					need += touch + stopApart
					continue
				}
				need += max(b.keyLeast(), wide+2*keySide)
			}
			if need <= room {
				break
			}
		}
		return size
	}).Get
}

func (b *barView) signSize() float32 {
	return min(20*min(max(b.scale(), 1), keyGrows), b.keyWidth()*0.6)
}

func (b *barView) word(label string, on func() bool, size func() float32) ui.Element {
	return txt(label, keyFont, tone.Text).Style(s.NoWrap(true), s.TextColor(keyInk(on)), s.FontSize(size))
}

func (b *barView) sign(name string, on func() bool) {
	if svg := icon(name); svg != nil {
		ui.Icon(svg).Style(s.Size(func() s.Length { return s.Px(b.signSize()) }), s.NoShrink(true), s.TextColor(keyInk(on)))
	}
}

func never() bool { return false }

func (b *barView) key(k termview.BarKey, size func() float32) {
	press := func() { b.a.pressKey(b.route(), k) }
	switch k.Entry {
	case stopEntry:
		b.stopKey()
		return
	case modeEntry:
		b.face("Mode", never, func() { b.a.nextMode(b.route()) }, func() { b.word("Mode", never, size) })
		return
	case actionInbox:
		b.face(barLabel(k), never, press, func() { b.sign(signs[k.Entry], never) })
		return
	case "send:left", "send:up", "send:down", "send:right":
		b.look(repeats(barLabel(k), arrowStep, press), never, func() { b.sign(signs[k.Entry], never) })
		return
	}
	on := func() bool { return k.Kind == termview.LatchMod && b.health().held&k.Mod != 0 }
	locked := func() bool { return k.Kind == termview.LatchMod && b.health().locked&k.Mod != 0 }
	label := barLabel(k)
	el := b.face(label, on, press, func() {
		b.word(label, on, size)
		ui.Show(locked, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(7), s.Height(2), s.Radius(1), s.Background(tone.Accent))
		})
	}).Description(func() string {
		switch {
		case locked():
			return "Locked"
		case on():
			return "On for the next key"
		}
		return ""
	})
	b.moreOf(el, k.Entry)
}

func (b *barView) stopKey() {
	b.face("Stop", never, func() { b.a.stopWork(b.route()) }, func() {
		b.sign(signs[stopEntry], never)
		ui.Show(b.roomy, func() { b.word("Stop", never, b.keySize) })
	}).Style(s.MinWidth(touch), s.MarginLeft(stopApart))
}

// repeats is a key that a tap presses once. A finger that holds it presses it
// again after each step.
func repeats(label string, step time.Duration, fn func()) ui.Element {
	c := ui.Current()
	var stop func()
	held := false
	quit := func() {
		if stop != nil {
			stop()
			stop = nil
		}
	}
	var next func()
	next = func() {
		held = true
		fn()
		stop = c.After(step, next)
	}
	ui.OnCleanup(quit)
	return springy(ui.ButtonBase().Style(s.MinHeight(touch), s.NoShrink(true)).Label(label).OnClick(func() {
		if !held {
			fn()
		}
		held = false
	}), func(down bool) {
		quit()
		if down {
			held = false
			stop = c.After(holdWait, next)
		}
	})
}

func (b *barView) actionsKey() {
	a := b.a
	on := func() bool { return a.term.bar.tray.Get() != trayShut }
	b.face("Actions", on, func() {
		if a.term.bar.tray.Peek() != trayShut {
			a.shutTray()
			return
		}
		b.open(trayActions)
	}, func() {
		b.sign("layout-grid", on)
		ui.Show(b.roomy, func() { b.word("Actions", on, b.keySize).Style(s.NoShrink(true)) })
	}).Style(s.Grow(0), s.NoShrink(true), s.MinWidth(b.keyWidth), s.PaddingLeft(b.wordSide), s.PaddingRight(b.wordSide))
}

// wordSide is the room at each side of a key with an icon and a name.
func (b *barView) wordSide() float32 {
	if b.roomy() {
		return 12
	}
	return keySide
}

func (b *barView) keyboardKey() {
	b.face("Keyboard", never, func() {
		if v := b.a.viewIn(b.route()); v != nil {
			v.p.Used()
			if v.keys.Focused() && v.up() {
				v.box.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
				return
			}
			v.write()
		}
	}, func() { b.sign("keyboard", never) }).Style(s.Grow(0), s.NoShrink(true), s.MinWidth(b.keyWidth))
}

func (a *App) viewIn(r Route) *paneView {
	if p := a.openOf(r); p != nil && len(p.views) > 0 {
		return p.views[len(p.views)-1]
	}
	return nil
}

func (a *App) pressKey(r Route, k termview.BarKey) {
	p := a.openOf(r)
	if p == nil {
		return
	}
	p.Used()
	t := p.Term()
	if k.Kind == termview.LatchMod {
		a.pressMod(t, k.Mod)
		p.check()
		return
	}
	send, action := t.Press(k)
	if v := a.viewIn(r); v != nil {
		v.send(send)
	}
	p.check()
	a.runAction(r, action)
}

func (a *App) pressMod(t *termview.Term, m termview.Mods) {
	b, now := &a.term.bar, a.now()
	switch {
	case t.Locked()&m != 0:
		t.Lock(m, false)
	case t.Latched()&m != 0 && b.modTap == m && now.Sub(b.modAt) < lockWithin:
		t.Lock(m, true)
	default:
		t.Latch(m)
	}
	b.modTap, b.modAt = m, now
}

func (a *App) pressNamed(r Route, entry string) {
	if k, err := termview.ParseBarKey(entry); err == nil {
		a.pressKey(r, k)
	}
}

func (a *App) barOrder() []termview.BarKey {
	return inOrder(slices.Clone(a.term.bar.keys), a.Settings().KeyOrder)
}

type prefixSet struct {
	Leader string              `json:"leader"`
	Keys   map[string][]string `json:"prefix_keys"`
}

func (a *App) readPrefix(machine string) {
	go func() {
		var set prefixSet
		if err := a.B.Call(machine, "list-keys", nil, &set); err != nil || set.Leader == "" {
			return
		}
		a.later(func() {
			was := a.term.bar.prefixes[machine]
			a.term.bar.prefixes[machine] = set
			if a.menus.open.Peek() && !reflect.DeepEqual(was, set) {
				a.menus.show(a.menus.pages)
			}
		})
	}()
}

func (p prefixSet) key(ids []string) string {
	for _, id := range ids {
		if k := p.Keys[id]; len(k) > 0 {
			return k[0]
		}
	}
	return ""
}

func (a *App) prefixKey(r Route, text string) bool {
	if a.term.bar.tray.Peek() != trayPrefix {
		return false
	}
	set, ok := a.term.bar.prefixes[r.Machine]
	if !ok {
		return false
	}
	ch, _ := utf8.DecodeRuneInString(text)
	name := string(ch)
	if name == " " {
		name = "space"
	}
	a.shutTray()
	for _, act := range a.prefixActions() {
		for _, id := range act.ids {
			if slices.Contains(set.Keys[id], name) {
				act.run(r)
				return true
			}
		}
	}
	a.say("The app has no action for "+name+" after the prefix.", nil)
	return true
}

func chordName(chord string) string {
	parts := strings.Split(chord, "+")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "+")
}
