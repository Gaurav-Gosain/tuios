package phone

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	keyGap     = 6
	barPad     = 12
	barCorner  = 28
	barMiddle  = 560
	keysInRow  = 7
	keyLeast   = 40
	keyMost    = 58
	boardWidth = 48
	keyCorner  = 14
	keyGrows   = 1.25
	lockWithin = 400 * time.Millisecond
	arrowStep  = 55 * time.Millisecond
	holdWait   = 400 * time.Millisecond
)

type keyBar struct {
	keys     []termview.BarKey
	pick     *ui.Signal[barPick]
	tray     *ui.Signal[trayKind]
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
	size ui.Reader[ui.Size]
	row  ui.Element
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

func (a *App) keyBar(at *ui.Memo[barAt]) {
	b, safe := &barView{a: a, at: at}, ui.Current().SafeArea()
	ui.OnCleanup(a.shutTray)
	ui.Watch(func() string { return at.Get().key() }, func(now, was string) {
		if now != was && was != "" {
			a.shutTray()
		}
	})
	column(s.NoShrink(true), s.Position(s.Relative)).KeepFocus().Children(func() {
		b.row = row(s.MinHeight(appui.KeyBarHeight), s.PaddingY(4), s.NoShrink(true), s.Background(b.ground), s.PaddingLeft(barPad-keyGap/2), s.PaddingRight(func() float32 { return b.end() - keyGap/2 }))
		b.size = b.row.Size()
		ui.Watch(func() float32 { return b.size.Get().Height }, func(h, _ float32) { b.takes(func(n *barSize) { n.keys = h }) })
		ui.OnCleanup(func() { b.takes(func(n *barSize) { n.keys = 0 }) })
		b.row.Children(b.parts)
		ui.Show(func() bool { return a.term.bar.tray.Get() != trayShut }, b.openTray)
		ui.Show(func() bool { return !a.wide() }, func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(s.Percent(100)), s.Height(func() s.Length { return s.Px(safe.Get().Bottom) }), s.Background(b.ground))
		})
	})
}

func (b *barView) takes(set func(*barSize)) {
	n := b.a.term.bar.room.Peek()
	set(&n)
	b.a.term.bar.room.Set(n)
}

func (b *barView) route() Route { return b.at.Peek().Route }

func (b *barView) end() float32 {
	if b.a.wide() {
		return barCorner
	}
	return barPad
}

// ground is the color under the keys. On a phone the sheet of the pane goes on
// to the edge of the screen.
func (b *barView) ground() s.Color {
	if b.a.wide() {
		return tone.Ground
	}
	return tone.Pane
}

func (b *barView) middle() bool { return b.size.Get().Width >= barMiddle }

func (b *barView) wordRoom() float32 {
	if b.middle() {
		return 9
	}
	return 5
}

func (b *barView) keyWidth() float32 {
	room := b.size.Get().Width - barPad - b.end() - boardWidth
	return min(max((room-keysInRow*keyGap)/keysInRow, keyLeast), keyMost)
}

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

func (b *barView) parts() {
	ui.Show(b.steers, b.agentKeys)
	b.slide(func() []termview.BarKey {
		b.a.on()
		keys := b.a.barOrder()
		if b.steers() && b.a.Settings().KeyOrder == nil && keys[0].Entry == "send:esc" {
			keys = slices.Insert(keys[1:], keysInRow-1, keys[0])
		}
		if !b.middle() {
			keys = slices.Insert(keys, min(keysInRow, len(keys)), termview.BarKey{Entry: actionsEntry})
		}
		return keys
	})
	ui.Show(b.middle, b.actionsKey)
	b.keyboardKey()
}

const actionsEntry = "actions"

func barEntry(k termview.BarKey) string { return k.Entry }

var keyNames = map[string]string{
	actionInbox: "Inbox", "send:ctrl+c": "^C", "send:esc": "Esc", "send:tab": "Tab", "modifier:ctrl": "Ctrl", "modifier:alt": "Alt",
	"send:left": "Left", "send:up": "Up", "send:down": "Down", "send:right": "Right",
	"send:home": "Home", "send:end": "End", "send:pgup": "PgUp", "send:pgdown": "PgDn",
}

func barLabel(k termview.BarKey) string { return cmp.Or(keyNames[k.Entry], k.Label) }

type extraKey struct {
	words string
	keys  []string
}

func extra(words string, keys ...string) extraKey { return extraKey{words, keys} }

// moreKeys are the keys that a long press on a key of the bar gives.
var moreKeys = map[string][]extraKey{
	"send:esc": {extra("Two times, to go back in a conversation", "esc", "esc")},
	"send:tab": {extra("Go back, or change the mode of an agent", "shift+tab")},
	"modifier:ctrl": {
		extra("Stop the program", "ctrl+c"), extra("End the input", "ctrl+d"), extra("Pause the program", "ctrl+z"),
		extra("Clear the screen", "ctrl+l"), extra("Search old commands", "ctrl+r"), extra("Go to the start of the line", "ctrl+a"),
		extra("Go to the end of the line", "ctrl+e"), extra("Delete the word before", "ctrl+w"), extra("Delete the line", "ctrl+u"),
	},
	"modifier:alt": {
		extra("Start a new line", "alt+enter"), extra("Go back one word", "alt+b"),
		extra("Go forward one word", "alt+f"), extra("Delete the next word", "alt+d"),
	},
	"send:ctrl+c": {extra("End the input", "ctrl+d"), extra("Pause the program", "ctrl+z"), extra("Force the program to stop", "ctrl+\\")},
}

func (b *barView) moreOf(el ui.Element, entry string) {
	more := moreKeys[entry]
	if len(more) == 0 {
		return
	}
	el.ContextMenu(func(m *ui.Menu) {
		menuLook(m)
		for _, k := range more {
			m.Item(chordName(k.keys[0])).Subtitle(k.words).OnClick(func() {
				for _, name := range k.keys {
					b.a.pressNamed(b.route(), "send:"+name)
				}
			})
		}
	})
}

var keyFont = appui.Font{Size: font.Line.Size, Line: font.Line.Line, Weight: font.Button.Weight}

// face is a key. The room around it takes a touch too, so that a key on a
// narrow phone is as wide as a finger needs.
func (b *barView) face(label string, wide func() float32, on func() bool, fn, body func()) ui.Element {
	return b.look(tap(label, fn), wide, on, body)
}

func (b *barView) look(key ui.Element, wide func() float32, on func() bool, body func()) ui.Element {
	return key.KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Stretch), s.PaddingX(keyGap/2), s.Pressed(s.Background(tone.Fill.Alpha(0))), s.MinWidth(func() float32 { return wide() + keyGap })).Children(func() {
		row(s.Grow(1), s.MinHeight(touch), s.PaddingX(b.wordRoom), s.Gap(7), s.Radius(keyCorner), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
			if on() {
				return tone.PrimBg
			}
			return tone.Fill
		})).Children(body)
	})
}

func keyInk(on func() bool) func() s.Color {
	return func() s.Color {
		if on() {
			return tone.PrimFg
		}
		return tone.Text
	}
}

func keyWord(label string, on func() bool) ui.Element {
	scale := textScale()
	return txt(label, keyFont, tone.Text).Style(s.SingleLine(true), s.TextColor(keyInk(on)), s.FontSize(func() float32 { return keyFont.Size * min(scale(), keyGrows) }))
}

func never() bool { return false }

func (b *barView) key(k termview.BarKey) {
	switch k.Entry {
	case actionsEntry:
		b.actionsKey()
		return
	case "send:left", "send:up", "send:down", "send:right":
		way := strings.TrimPrefix(k.Entry, "send:")
		b.look(repeats(barLabel(k), arrowStep, func() { b.a.pressKey(b.route(), k) }), b.keyWidth, never, func() { Icon("arrow-"+way, 19, tone.Text) })
		return
	}
	on := func() bool { return k.Kind == termview.LatchMod && b.health().held&k.Mod != 0 }
	locked := func() bool { return k.Kind == termview.LatchMod && b.health().locked&k.Mod != 0 }
	label := barLabel(k)
	el := b.face(label, b.keyWidth, on, func() { b.a.pressKey(b.route(), k) }, func() {
		keyWord(label, on)
		ui.Show(locked, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(6), s.Height(3), s.Radius(1.5), s.Background(tone.PrimFg))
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

func (b *barView) slide(keys func() []termview.BarKey) {
	st := ui.NewScrollState()
	ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), columnStyle, s.Position(s.Relative)).Children(func() {
		row(s.Overflow(s.ScrollX), s.Width(s.Fill)).Scrollbars(false).TrackScroll(st).Children(func() {
			ui.For(keys, barEntry, b.key)
		})
		fade := func(edge s.Attr, angle float32) {
			ui.DynamicOn(func() bool { return b.a.wide() }, func(bool) {
				g := ui.Untrack(b.ground)
				ui.Box().PassThrough(true).Style(s.Position(s.Absolute), edge, s.Top(0), s.Bottom(0), s.Width(14), ui.GradientFill(ui.LinearGradient{From: g.Alpha(0), To: g, Angle: angle}))
			})
		}
		ui.Show(func() bool { return st.MaxX() > st.X()+1 }, func() { fade(s.Right(0), 90) })
		ui.Show(func() bool { return st.X() > 1 }, func() { fade(s.Left(0), 270) })
	})
}

func (b *barView) agentKeys() {
	idle := func() bool { ag := b.agent(); return ag == nil || ag.State != dc.AgentWorking }
	b.face("Stop", b.keyWidth, never, func() { b.a.pressNamed(b.route(), "send:esc") }, func() {
		ui.Box().Style(s.Size(s.Px(13)), s.Radius(3.5), s.NoShrink(true), s.Background(tone.Err))
		ui.Show(b.middle, func() { keyWord("Stop", never) })
	}).Disabled(idle)
	b.face("Mode", b.keyWidth, never, func() { b.a.pressNamed(b.route(), "send:shift+tab") }, func() { keyWord("Mode", never) })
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
	on := func() bool { k := a.term.bar.tray.Get(); return k == trayActions || k == trayPrefix }
	b.face("Actions", b.keyWidth, on, func() {
		if a.term.bar.tray.Peek() == trayPrefix {
			a.shutTray()
			return
		}
		a.showTray(trayActions, b.route())
	}, func() {
		Icon("layout-grid", 20, tone.Text).Style(s.TextColor(keyInk(on)))
		ui.Show(b.middle, func() { keyWord("Actions", on) })
	})
}

func (b *barView) keyboardKey() {
	idle := func() bool { return !b.a.keyboardUp() }
	b.face("Keyboard", func() float32 { return boardWidth }, idle, func() {
		if v := b.a.viewIn(b.route()); v != nil {
			v.p.Used()
			if v.keys.Focused() && v.up() {
				v.box.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
				return
			}
			v.write()
		}
	}, func() { Icon("keyboard", 21, tone.Text).Style(s.TextColor(keyInk(idle))) })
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
		a.later(func() { a.term.bar.prefixes[machine] = set })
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
