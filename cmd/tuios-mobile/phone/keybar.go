package phone

import (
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
	keyGap     = 5
	barPad     = 8
	barCorner  = 28
	barWide    = 840
	barMiddle  = 560
	lockWithin = 400 * time.Millisecond

	arrowStart = 12
	arrowStop  = 6
	arrowStep  = 55 * time.Millisecond
	holdWait   = 400 * time.Millisecond
)

type keyBar struct {
	keys     []termview.BarKey
	flip     *ui.Signal[bool]
	tray     *ui.Signal[trayKind]
	lift     *ui.Signal[trayLift]
	room     *ui.Signal[barSize]
	prefixes map[string]prefixSet
	modTap   termview.Mods
	modAt    time.Time
}

type barSize struct{ keys, tray float32 }

func (a *App) keysRoom() float32 {
	n := a.term.bar.room.Get()
	return n.keys + n.tray
}

func newKeyBar() keyBar {
	return keyBar{
		keys: termview.DefaultBar([]termview.BarAction{{Action: actionInbox, Label: "Inbox"}}), prefixes: map[string]prefixSet{},
		flip: ui.NewSignal(false), tray: ui.NewSignal(trayShut), lift: ui.NewSignal(trayLift{}), room: ui.NewSignal(barSize{}),
	}
}

func (a *App) flipKeyBar() { a.term.bar.flip.Update(func(on bool) bool { return !on }) }

func (a *App) keyBarShown() bool {
	on := a.lay.Get().KeyBar || a.Settings().KeyBar == KeyBarAlways
	return on != a.term.bar.flip.Get()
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
			a.term.bar.flip.Set(false)
		}
	})
	ui.Show(func() bool { return at.Get().on }, func() { a.keyBar(at) })
}

func (a *App) keyBar(at *ui.Memo[barAt]) {
	b := &barView{a: a, at: at}
	ui.OnCleanup(a.shutTray)
	ui.Watch(func() string { return at.Get().key() }, func(now, was string) {
		if now != was && was != "" {
			a.shutTray()
		}
	})
	column(s.NoShrink(true), s.Position(s.Relative)).KeepFocus().Children(func() {
		ui.Show(func() bool { return a.term.bar.tray.Get() != trayShut }, b.openTray)
		b.row = row(s.MinHeight(appui.KeyBarHeight), s.PaddingY(4), s.NoShrink(true), s.PaddingLeft(barPad), s.Gap(keyGap), s.PaddingRight(b.end))
		b.size = b.row.Size()
		ui.Watch(func() float32 { return b.size.Get().Height }, func(h, _ float32) { b.takes(func(n *barSize) { n.keys = h }) })
		ui.OnCleanup(func() { b.takes(func(n *barSize) { n.keys = 0 }) })
		b.row.Children(b.parts)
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

func (b *barView) wide() bool   { return b.size.Get().Width >= barWide }
func (b *barView) middle() bool { return b.size.Get().Width >= barMiddle }

func (b *barView) keyWidth() float32 {
	if b.wide() {
		return 58
	}
	return touch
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
	a := b.a
	keys := func() []termview.BarKey {
		a.on()
		return a.barOrder()
	}
	first := func() int { return min(4, len(keys())) }
	ui.Show(b.wide, func() {
		ui.For(func() []termview.BarKey { return keys()[:first()] }, barEntry, b.key)
		ui.Box().Style(s.Size(s.Px(1)), s.Height(22), s.NoShrink(true), s.Margin(0, 4), s.Background(tone.Line2))
	})
	ui.Show(b.steers, b.agentKeys)
	b.slide(func() []termview.BarKey {
		if b.wide() {
			return keys()[first():]
		}
		ks := keys()
		if b.steers() && a.Settings().KeyOrder == nil && len(ks) > 3 && ks[0].Entry == "send:esc" {
			ks = slices.Insert(ks[1:], 3, ks[0])
		}
		return ks
	})
	ui.Show(b.middle, b.arrowKeys, b.arrowKey)
	b.actionsKey()
	b.keyboardKey()
}

func barEntry(k termview.BarKey) string { return k.Entry }

func barLabel(k termview.BarKey) string {
	switch k.Entry {
	case actionInbox:
		return "Inbox"
	case "send:ctrl+c":
		return "^C"
	}
	return k.Label
}

var keyFont = appui.Font{Size: font.Line.Size, Line: font.Line.Line, Weight: font.Button.Weight}

func (b *barView) face(label string, on func() bool, rest s.Color, fn func()) ui.Element {
	return tap(label, fn).KeepFocus().Style(s.Direction(s.Horizontal), s.MinHeight(touch), s.MinWidth(b.keyWidth), s.PaddingX(8), s.Gap(7), s.Radius(appui.KeyRadius), s.Align(s.Center), s.Justify(s.Center),
		s.Background(func() s.Color {
			if on() {
				return tone.PrimBg
			}
			return rest
		}), s.Pressed(s.Opacity(0.7)))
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
	return txt(label, keyFont, tone.Text).Style(s.SingleLine(true), s.TextColor(keyInk(on)))
}

func never() bool { return false }

func (b *barView) key(k termview.BarKey) {
	on := func() bool { return k.Kind == termview.LatchMod && b.health().held&k.Mod != 0 }
	locked := func() bool { return k.Kind == termview.LatchMod && b.health().locked&k.Mod != 0 }
	label := barLabel(k)
	b.face(label, on, tone.Fill, func() { b.a.pressKey(b.route(), k) }).Description(func() string {
		switch {
		case locked():
			return "Locked"
		case on():
			return "On for the next key"
		}
		return ""
	}).Children(func() {
		keyWord(label, on)
		ui.Show(locked, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(6), s.Height(3), s.Radius(1.5), s.Background(tone.PrimFg))
		})
	})
}

func (b *barView) slide(keys func() []termview.BarKey) {
	st := ui.NewScrollState()
	ground := func() s.Color {
		if b.a.wide() {
			return tone.Pane
		}
		return tone.Ground
	}
	ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), columnStyle, s.Position(s.Relative)).Children(func() {
		row(s.Overflow(s.Scroll), s.Width(s.Fill), s.Gap(keyGap)).Scrollbars(false).TrackScroll(st).Children(func() {
			ui.For(keys, barEntry, b.key)
		})
		ui.Show(func() bool { return st.MaxX() > st.X()+1 }, func() {
			ui.DynamicOn(func() bool { return b.a.wide() }, func(bool) {
				g := ui.Untrack(ground)
				ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Width(14), ui.GradientFill(ui.LinearGradient{From: g.Alpha(0), To: g, Angle: 90}))
			})
		})
	})
}

func (b *barView) agentKeys() {
	idle := func() bool { ag := b.agent(); return ag == nil || ag.State != dc.AgentWorking }
	b.face("Stop", never, tone.Fill, func() { b.a.pressNamed(b.route(), "send:esc") }).Disabled(idle).Children(func() {
		ui.Box().Style(s.Size(s.Px(13)), s.Radius(3.5), s.NoShrink(true), s.Background(tone.Err))
		ui.Show(b.middle, func() { keyWord("Stop", never) })
	})
	b.face("Mode", never, tone.Fill, func() { b.a.pressNamed(b.route(), "send:shift+tab") }).Children(func() { keyWord("Mode", never) })
}

func (b *barView) arrowKeys() {
	row(s.MinHeight(touch), s.NoShrink(true), s.Radius(appui.KeyRadius), s.Background(tone.Fill2), s.PaddingX(4)).Children(func() {
		for _, d := range []string{"left", "down", "up", "right"} {
			repeats(tap(d, nil), arrowStep, func() { b.a.pressNamed(b.route(), "send:"+d) }).KeepFocus().
				Style(s.MinWidth(46), s.MinHeight(touch), s.Align(s.Center), s.Justify(s.Center), s.Radius(appui.KeyRadius)).Children(func() {
				Icon("arrow-"+d, 18, tone.Text)
			})
		}
	})
}

func repeats(el ui.Element, step time.Duration, fn func()) ui.Element {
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
	return el.OnPress(func(down bool) {
		quit()
		if down {
			held = false
			stop = c.After(holdWait, next)
		}
	}).OnClick(func() {
		if !held {
			fn()
		}
		held = false
	})
}

type arrowDrag struct {
	finger  uint64
	dir     string
	dragged bool
}

func (d *arrowDrag) turn(dx, dy float32) bool {
	was := d.dir
	switch far := max(abs(dx), abs(dy)); {
	case far < arrowStop:
		d.dir = ""
	case far < arrowStart && was == "":
	case abs(dx) > abs(dy) && dx > 0:
		d.dir = "right"
	case abs(dx) > abs(dy):
		d.dir = "left"
	case dy > 0:
		d.dir = "down"
	default:
		d.dir = "up"
	}
	if d.dir != "" {
		d.dragged = true
	}
	return d.dir != "" && d.dir != was
}

func (b *barView) arrowKey() {
	a, c := b.a, ui.Current()
	on := func() bool { return a.term.bar.tray.Get() == trayArrows }
	dir := ui.NewSignal("")
	var d arrowDrag
	var stop func()
	quit := func() {
		if stop != nil {
			stop()
			stop = nil
		}
	}
	ui.OnCleanup(quit)
	send := func() { a.pressNamed(b.route(), "send:"+d.dir) }
	var again func()
	again = func() {
		send()
		stop = c.After(arrowStep, again)
	}
	b.face("Arrows", on, tone.Fill2, func() {
		if !d.dragged {
			a.showTray(trayArrows, b.route())
		}
	}).OnTouch(func(f ui.Touch) {
		switch {
		case f.Phase == ui.TouchBegan:
			quit()
			d = arrowDrag{finger: f.ID}
		case d.finger != f.ID:
		case f.Phase == ui.TouchMoved:
			if d.turn(f.X-f.StartX, f.Y-f.StartY) {
				quit()
				send()
				stop = c.After(holdWait, again)
			} else if d.dir == "" {
				quit()
			}
		default:
			quit()
			d.dir = ""
		}
		dir.Set(d.dir)
	}).Children(func() {
		ink := func(way string) func() s.Color {
			rest := keyInk(on)
			return func() s.Color {
				if dir.Get() == way {
					return tone.Accent
				}
				return rest()
			}
		}
		mark := func(way string, at s.Attr) {
			ui.Icon(icon("chevron-"+way)).Style(s.Position(s.Absolute), s.Size(s.Px(13)), s.TextColor(ink(way)), at)
		}
		mid := func() float32 { return b.keyWidth()/2 - 6.5 }
		mark("up", s.Of(s.Left(mid), s.Top(4)))
		mark("down", s.Of(s.Left(mid), s.Bottom(4)))
		mark("left", s.Of(s.Left(4), s.Top(15.5)))
		mark("right", s.Of(s.Right(4), s.Top(15.5)))
	})
}

func (b *barView) actionsKey() {
	a := b.a
	on := func() bool { k := a.term.bar.tray.Get(); return k == trayActions || k == trayPrefix }
	b.face("Actions", on, tone.Fill2, func() {
		if a.term.bar.tray.Peek() == trayPrefix {
			a.shutTray()
			return
		}
		a.showTray(trayActions, b.route())
	}).Children(func() {
		Icon("layout-grid", 20, tone.Text).Style(s.TextColor(keyInk(on)))
		ui.Show(b.middle, func() { keyWord("Actions", on) })
	})
}

func (b *barView) keyboardKey() {
	b.face("Keyboard", never, tone.Fill2, func() {
		if v := b.a.viewIn(b.route()); v != nil {
			v.p.Used()
			if v.keys.Focused() && v.up() {
				v.box.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
				return
			}
			v.write()
		}
	}).Children(func() { Icon("keyboard", 20, tone.Text) })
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

func arrowEntry(k termview.BarKey) bool {
	switch k.Entry {
	case "send:up", "send:down", "send:left", "send:right":
		return true
	}
	return false
}

func (a *App) barOrder() []termview.BarKey {
	keys, order := slices.DeleteFunc(slices.Clone(a.term.bar.keys), arrowEntry), a.Settings().KeyOrder
	place := func(k termview.BarKey) int {
		if i := slices.Index(order, k.Entry); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(keys, func(x, y termview.BarKey) int { return place(x) - place(y) })
	return keys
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
