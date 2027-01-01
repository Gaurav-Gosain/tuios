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
	panelEdge   = margin
	panelTop    = 8
	panelUnder  = 0
	keyInset    = 2
	panelPad    = keyInset
	panelCorner = keyCorner + keyInset + panelPad
	keysInRow   = 7
	keyRoomy    = 56
	keySide     = 3
	stopApart   = 8
	keySmall    = 10.5
	keyCorner   = 10
	keyGrows    = 1.25
	pageDot     = 4
	dotRoom     = 8
	lockWithin  = 400 * time.Millisecond
	arrowStep   = 55 * time.Millisecond
	holdWait    = 400 * time.Millisecond
)

type keyBar struct {
	commands, order *ui.Signal[bool]
	target          *paneView
	keys            []termview.BarKey
	pick            *ui.Signal[barPick]
	tray            *ui.Signal[tray]
	lift            *ui.Signal[trayLift]
	room            *ui.Signal[barSize]
	prefixes        map[string]prefixSet
	modTap          termview.Mods
	modAt           time.Time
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
		commands: ui.NewSignal(false), order: ui.NewSignal(false), keys: phoneKeys(), prefixes: map[string]prefixSet{},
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
	a     *App
	at    *ui.Memo[barAt]
	win   ui.Reader[ui.Size]
	safe  ui.Reader[ui.Insets]
	size  ui.Reader[ui.Size]
	box   *ui.Memo[trayBox]
	grow  func() float32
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
		keys := row(s.NoShrink(true), s.Align(s.Stretch))
		b.size = keys.Size()
		b.pages = ui.NewMemo(b.paged)
		keys.Style(s.MinHeight(func() float32 {
			if b.pages.Get().paired {
				return 2*touch + 2*panelPad + b.dotRoom()
			}
			return touch + 2*panelPad + b.dotRoom()
		}), s.PaddingTop(panelPad), s.PaddingBottom(func() float32 { return panelPad + b.dotRoom() }))
		b.box = ui.NewMemo(func() trayBox { return b.plan(a.term.bar.tray.Get()) })
		b.grow = ui.AnimateTo(func() float32 { return b.box.Get().h }, overSpring).Get
		panel.Style(s.Position(s.Absolute), s.Left(panelEdge-panelPad), s.Right(panelEdge-panelPad), s.Bottom(panelUnder), s.Top(func() float32 { return panelTop - b.grow() }), s.Radius(panelCorner), s.Background(s.LightDark(tone.Ground, tone.Raised)))
		b.shows = ui.NewSignal(ui.Untrack(b.box.Get))
		ui.Watch(b.box.Get, func(n, _ trayBox) {
			if n.kind != kindShut {
				b.shows.Set(n)
			}
		})
		ui.Show(func() bool { return a.term.bar.tray.Get() != trayShut }, b.openTray)
		ui.Show(func() bool { return a.term.bar.tray.Get() != trayShut || b.grow() > 1 }, b.trayFace)
		ui.Watch(func() float32 { return b.size.Get().Height + panelTop + panelUnder }, func(h, _ float32) { b.takes(func(n *barSize) { n.keys = h }) })
		ui.Watch(b.grow, func(h, _ float32) { b.takes(func(n *barSize) { n.tray = max(0, h) }) })
		ui.OnCleanup(func() { a.term.bar.room.Set(barSize{}) })
		keys.Children(b.parts)
		ui.DynamicOn(func() int {
			if b.dotRoom() == 0 {
				return 0
			}
			return b.pages.Get().count
		}, b.dots)
	})
}

func (b *barView) takes(set func(*barSize)) {
	n := b.a.term.bar.room.Peek()
	set(&n)
	b.a.term.bar.room.Set(n)
}

func (b *barView) route() Route { return b.at.Peek().Route }

func (b *barView) ground() s.Color {
	if b.a.wide() {
		return tone.Ground
	}
	return tone.Pane
}

func (b *barView) roomy() bool {
	n := b.pages.Get()
	return !singleLineInput() && !n.paired && b.room() >= float32(n.per+n.fixed())*keyRoomy+80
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

type keyPages struct {
	paired, mode, working, arrows, split bool
	per, count                           int
	entries                              string
}

func (n keyPages) fixed() int {
	if n.paired {
		if n.mode || n.split {
			return 2
		}
		return 1
	}
	if n.mode {
		return 4
	}
	return 2
}

func (n keyPages) grid() bool { return n.paired && n.count > 1 }

func pagesFor(n int, width float32) (per, count int) {
	per = min(n, max(1, int(width/touch)-2))
	if per == 0 {
		return 0, 0
	}
	if per < n && per > keysInRow {
		per = min(per, max(keysInRow, n-4))
	}
	return per, (n + per - 1) / per
}

func (b *barView) room() float32 {
	w := b.size.Get().Width
	if w == 0 && !b.a.wide() {
		w = b.win.Get().Width - 2*panelEdge
	}
	return w - b.pendingWidth()
}

func (b *barView) keyWidth() float32 {
	n := b.pages.Get()
	if n.per == 0 {
		return touch
	}
	if n.paired {
		return max(touch, (b.room()-stopApart)/float32((n.per+1)/2+n.fixed()))
	}
	return min(max(touch, b.room()/float32(n.per+n.fixed())), keyRoomy)
}

func (b *barView) paged() keyPages {
	b.a.on()
	keys, w := b.a.barOrder(), b.room()
	if w <= 0 || len(keys) == 0 {
		return keyPages{}
	}
	ag := b.agent()
	n := keyPages{mode: steers(ag)}
	n.working = n.mode && ag != nil && ag.State == dc.AgentWorking
	var names []string
	for _, k := range keys {
		names = append(names, k.Entry)
	}
	n.entries = strings.Join(names, " ")
	slots := int(w/touch) - n.fixed()
	if slots < keysInRow+1 && !singleLineInput() && !(b.a.keyboardUp() && b.health().late > 0) {
		n.paired = true
		n.split = !n.mode && w >= 6*touch+stopApart
		cols := int((w-stopApart)/touch) - n.fixed()
		if cols >= 2 {
			n.per = min(keysInRow, 2*cols-1, len(keys))
			n.arrows = slices.Equal(names[:n.per], firstKeys)
			n.count = (len(keys) + n.per - 1) / n.per
			return n
		}
		n.paired = false
	}
	n.per, n.count = pagesFor(len(keys), w-float32(n.fixed()-2)*touch)
	return n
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
	ui.DynamicOn(b.pages.Get, func(n keyPages) {
		if n.per == 0 {
			return
		}
		keys := ui.Untrack(b.a.barOrder)
		ui.Box().Style(columnStyle, s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(touch), s.Position(s.Relative)).Children(func() {
			page := func(i int) {
				group := n.group(keys, i)
				size := b.fits(group)
				if n.paired {
					b.pairs(group, i, n, size)
					return
				}
				row(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					for _, k := range group {
						b.key(k, size)
					}
				})
			}
			if n.count == 1 {
				page(0)
				return
			}
			withMark(mobile.PageView(b.page, n.count, page), MarkPages)
		})
		if n.mode {
			mode := termview.BarKey{Entry: modeEntry}
			size := b.fits([]termview.BarKey{mode})
			drawMode := func() {
				b.tool("Mode", never, func() { b.a.nextMode(b.route()) }, func() { b.word("Mode", never, size) })
			}
			if n.paired {
				column(s.Width(b.keyWidth), s.NoShrink(true)).Children(func() {
					row(s.Height(touch)).Children(func() {
						if n.working {
							b.stopKey()
						}
					})
					row(s.Height(touch)).Children(drawMode)
				})
			} else {
				column(s.Width(b.keyWidth), s.NoShrink(true)).Children(func() {
					if n.working {
						b.stopKey()
					}
				})
				column(s.Width(b.keyWidth), s.NoShrink(true)).Children(drawMode)
			}
		}
		if n.split {
			column(s.Width(b.keyWidth), s.NoShrink(true)).Children(b.splitKeys)
		}
		if n.paired {
			column(s.Width(b.keyWidth), s.NoShrink(true)).Children(func() { b.actionsKey(); b.keyboardKey() })
		} else {
			b.actionsKey()
			b.keyboardKey()
		}
	})
}

func (b *barView) splitKeys() {
	a := b.a
	right, down, _, _, _, _ := a.paneActions()
	key := func(name string, action barAction) {
		b.tool(name, never, func() {
			r := b.route()
			a.shutTray()
			action.run(r)
		}, func() { Icon(action.icon, 20, tone.Accent) }).Disabled(func() bool {
			a.on()
			return !a.mayOpen(b.at.Get().Machine)
		}).PressKey(func() string { return b.at.Get().key() })
	}
	key("Split pane right", right)
	key("Split pane down", down)
}

func (n keyPages) group(keys []termview.BarKey, i int) []termview.BarKey {
	if i == 0 {
		return keys[:n.per]
	}
	rest := keys[n.per:]
	if n.grid() && n.count == 3 {
		cut := slices.IndexFunc(rest, func(k termview.BarKey) bool { return k.Kind == termview.RunAction })
		if cut > 0 && cut <= n.per && len(rest)-cut <= n.per {
			if i == 1 {
				return rest[:cut]
			}
			return rest[cut:]
		}
	}
	return rest[(i-1)*len(rest)/(n.count-1) : i*len(rest)/(n.count-1)]
}

func (n keyPages) keyAt(col, row, page, count int) int {
	columns := (n.per + 1) / 2
	if n.arrows && col == columns-1 {
		return n.per - row
	}
	if page == 0 {
		return 2*col + row
	}
	if n.arrows {
		columns = min(columns-1, (count+1)/2)
		if col >= columns {
			return n.per + 1
		}
	}
	return columns*row + col
}

func (b *barView) pairs(keys []termview.BarKey, page int, n keyPages, size func() float32) {
	cols := (n.per + 1) / 2
	column(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		for j := range 2 {
			row(s.Height(touch), s.Align(s.Stretch), s.PaddingRight(stopApart)).Children(func() {
				for i := range cols {
					k := n.keyAt(i, j, page, len(keys))
					switch {
					case k < len(keys):
						b.key(keys[k], size)
					case n.grid() && k == n.per:
						b.pageKey(page, n.count)
					case n.arrows && page > 0 && j == 1 && i == cols-1 && n.count > 2:
						b.tool("Previous key page", never, func() { b.page.Set(page - 1) }, func() { b.sign("chevron-left", never) })
					default:
						ui.Box().Style(s.Grow(1), s.Basis(0))
					}
				}
			})
		}
	})
}

func (b *barView) pageKey(page, count int) {
	name := "Next key page"
	if count == 2 && page == 1 {
		name = "Previous key page"
	}
	b.tool(name, never, func() { b.page.Set((page + 1) % count) }, func() {
		if count > 3 {
			txt(itoa(page+1)+" / "+itoa(count), font.Small, tone.Text).Style(s.FontSize(12), tabular, s.NoWrap(true))
			return
		}
		for i := range count {
			w, ink := float32(pageDot), tone.Text3
			if i == page {
				w, ink = 12, tone.Accent
			}
			ui.Box().Style(s.Width(w), s.Height(4), s.Radius(2), s.Background(ink))
		}
	})
}

func (b *barView) dotRoom() float32 {
	if n := b.pages.Get(); n.count > 1 && !n.grid() {
		return dotRoom
	}
	return 0
}

func (b *barView) dots(count int) {
	if count < 2 {
		return
	}
	row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(panelUnder+1), s.Justify(s.Center), s.Gap(4)).PassThrough(true).AccessHidden(true).Children(func() {
		for i := range count {
			ui.Box().Style(s.Size(s.Px(pageDot)), s.Radius(pageDot/2), ui.Animate(colorMove), s.Background(func() s.Color {
				if min(b.page.Get(), count-1) == i {
					return tone.Accent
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

func (b *barView) face(label string, on func() bool, fn, body func()) ui.Element {
	return b.look(tap(label, fn), false, on, body)
}

func (b *barView) tool(label string, on func() bool, fn, body func()) ui.Element {
	return b.look(tap(label, fn), true, on, body)
}

func (b *barView) look(key ui.Element, tool bool, on func() bool, body func()) ui.Element {
	return key.KeepFocus().Style(s.Position(s.Relative), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Grow(1), s.Basis(0), s.MinWidth(touch), s.PaddingX(keySide), s.MinHeight(touch), s.Radius(keyCorner+keyInset), s.Pressed(s.Background(tone.Accent.Alpha(0.55)))).Children(func() {
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(keyInset), s.Right(keyInset), s.Top(keyInset), s.Bottom(keyInset), s.Radius(keyCorner), s.Shadow(s.BoxShadow{Y: -1, Color: s.RGBA(0, 0, 0, 0.16), Inset: true}, s.BoxShadow{Y: 1, Color: tone.Edge, Inset: true}), ui.Animate(colorMove), s.Background(func() s.Color {
			if on() {
				return tone.PrimBg
			}
			if tool {
				return tone.Accent.Alpha(0.07)
			}
			return s.LightDark(tone.White, tone.White.Alpha(0.09))
		}))
		body()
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

func (b *barView) keySize() float32 {
	return min(keyFont.Size*min(b.scale(), keyGrows), b.keyWidth()*0.41)
}

var signs = map[string]string{
	stopEntry: "circle-stop", actionInbox: "inbox", actionCommands: "file-text", actionLast: "undo-2", actionFind: "search",
	"send:left": "arrow-left", "send:up": "arrow-up", "send:down": "arrow-down", "send:right": "arrow-right",
}

func (b *barView) labelWidth() float32 {
	n := b.pages.Get()
	if n.paired || n.per == 0 {
		return b.keyWidth()
	}
	spare := b.room() - float32(n.per)*touch - float32(n.fixed())*b.keyWidth()
	return max(b.keyWidth(), touch+min(12, max(0, spare)/3))
}

func (b *barView) fits(keys []termview.BarKey) func() float32 {
	return ui.NewMemo(func() float32 {
		size := b.keySize()
		for _, k := range keys {
			if signs[k.Entry] != "" {
				continue
			}
			width := ui.ShapeText(barLabel(k), s.Of(s.Font(UIFont), s.FontSize(size), s.FontWeight(keyFont.Weight)), 0).Width
			room := b.keyWidth()
			if wideLabel(k.Entry) {
				room = b.labelWidth()
			}
			room -= 2 * (keyInset + 5)
			if width > room {
				size = max(keySmall, size*room/width)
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

func wideLabel(entry string) bool {
	return entry == "send:home" || entry == "send:pgup" || entry == "send:pgdown"
}

func (b *barView) key(k termview.BarKey, size func() float32) {
	press := func() { b.a.pressKey(b.route(), k) }
	switch k.Entry {
	case stopEntry:
		b.stopKey()
		return
	case actionInbox, actionCommands, actionLast, actionFind:
		if k.Entry == actionInbox && b.a.terminalsOnly() {
			b.tool("Sessions", never, press, func() { b.sign("house", never) })
			return
		}
		b.tool(barLabel(k), never, press, func() { b.sign(signs[k.Entry], never) })
		return
	case "send:left", "send:up", "send:down", "send:right":
		b.look(repeats(barLabel(k), arrowStep, press), false, never, func() { b.sign(signs[k.Entry], never) })
		return
	}
	on := func() bool { return k.Kind == termview.LatchMod && b.health().held&k.Mod != 0 }
	locked := func() bool { return k.Kind == termview.LatchMod && b.health().locked&k.Mod != 0 }
	label := barLabel(k)
	el := b.face(label, on, press, func() {
		b.word(label, on, size)
		ui.Show(on, func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Bottom(8), s.Background(tone.PrimFg), s.Dynamic(func() s.Attr {
				if locked() {
					return s.Of(s.Left(14), s.Right(14), s.Height(2), s.Radius(1))
				}
				return s.Of(s.Left(s.Percent(50)), s.MarginLeft(-2), s.Size(s.Px(4)), s.Radius(2))
			}))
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
	if wideLabel(k.Entry) {
		el.Style(s.MinWidth(b.labelWidth))
	}
	b.moreOf(el, k.Entry)
}

func (b *barView) stopKey() ui.Element {
	return b.look(tap("Stop", func() { b.a.stopWork(b.route()) }), true, never, func() {
		Icon(signs[stopEntry], 20, tone.Err)
	})
}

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
	b.tool("Actions", on, func() {
		if a.term.bar.tray.Peek() != trayShut {
			a.shutTray()
			return
		}
		b.open(trayActions)
	}, func() {
		b.sign("layout-grid", on)
		ui.Show(b.roomy, func() { b.word("Actions", on, b.keySize).Style(s.NoShrink(true)) })
	}).Style(s.Grow(0), s.Basis(s.Auto), s.NoShrink(true), s.MinWidth(b.keyWidth), s.PaddingLeft(b.wordSide), s.PaddingRight(b.wordSide))
}

func (b *barView) wordSide() float32 {
	if b.roomy() {
		return 12
	}
	return keySide
}

func (b *barView) keyboardKey() {
	b.tool("Keyboard", b.a.keyboardUp, func() {
		if v := b.a.viewIn(b.route()); v != nil {
			v.p.Used()
			if v.keys.Focused() && v.up() {
				v.box.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
				return
			}
			v.write()
		}
	}, func() { b.sign("keyboard", b.a.keyboardUp) }).Style(s.Grow(0), s.Basis(s.Auto), s.NoShrink(true), s.MinWidth(b.keyWidth))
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
	keys := slices.Clone(a.term.bar.keys)
	if a.terminalsOnly() {
		for _, act := range []termview.BarAction{{Action: actionCommands, Label: "Commands"}, {Action: actionLast, Label: "Last pane"}, {Action: actionFind, Label: "Find"}} {
			keys = append(keys, termview.BarKey{Entry: act.Action, Action: act.Action, Kind: termview.RunAction, Label: act.Label})
		}
	}
	return inOrder(keys, a.Settings().KeyOrder)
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
