package phone

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
)

const (
	tilePad  = 6
	tileGap  = 4
	tileHigh = 60
	tileNeed = 66
	trayHead = 44
	// tileWords is the width of the longest name for each point of its size.
	tileWords = 5.35
	keyWords  = 6.3
	chordWide = 3.8
	tileSide  = 8
	// tileLeast is the part of its size that a name keeps, so that two names
	// stand beside each other.
	tileLeast = 0.85
	// trayLines is how many lines of the pane stay over the open tray. A window
	// with less room gets one row of actions.
	trayLines = 6
)

var tileFont = appui.Font{Size: 13, Line: 17, Weight: 500}

type trayKind int

const (
	kindShut trayKind = iota
	kindActions
	kindPrefix
	kindKeys
)

// tray is what the panel shows over the keys: the actions, what follows the
// prefix, or the keys that go with entry.
type tray struct {
	kind  trayKind
	entry string
}

var trayShut, trayActions, trayPrefix = tray{}, tray{kind: kindActions}, tray{kind: kindPrefix}

type trayLift struct {
	key string
	h   float32
}

// trayForm is how tiles stand: per in each row, the name under the icon or
// beside it.
type trayForm struct {
	per    int
	beside bool
	high   float32
	// side is the room beside the name of a tile that has it there.
	side float32
	// first is how many tiles the row has before More, and 0 without it.
	first int
}

type trayBox struct {
	tray
	form trayForm
	h    float32
	top  float32
}

// barAction is something that the person does with the pane. A key has a chord in
// the place of its icon.
type barAction struct {
	icon, chord, label, note string
	// full is the name for a person who does not see the icons.
	full string
	ids  []string
	run  func(Route)
	step func(Route) menuPage
	// short keeps the action in a tray with room for one row.
	short bool
}

func (x barAction) name() string {
	if x.chord != "" {
		return x.chord
	}
	return cmp.Or(x.full, x.label)
}

func (a *App) shutTray() { a.term.bar.tray.Set(trayShut) }

func (a *App) trayActions() []barAction {
	split, down, open, next, zoom, _ := a.paneActions()
	open.short, next.short = true, true
	return []barAction{open, split, down, next, zoom,
		{icon: "clipboard-paste", label: "Paste", run: func(r Route) { a.runAction(r, actionPaste) }, short: true},
		{icon: "search", label: "Find", run: a.openFind},
		{icon: "command", label: "Prefix", step: a.prefixPage}}
}

func (a *App) paneActions() (split, down, open, next, zoom, shut barAction) {
	split = barAction{icon: "columns-2", label: "Split right", ids: []string{"split_vertical"}, run: func(r Route) { a.splitPane(r, arrange.Right) }}
	down = barAction{icon: "rows-2", label: "Split down", ids: []string{"split_horizontal"}, run: func(r Route) { a.splitPane(r, arrange.Down) }}
	open = barAction{icon: "plus", label: "New pane", ids: []string{"new_window"}, run: a.newPane}
	next = barAction{icon: "chevrons-right", label: "Next pane", ids: []string{"prefix_next_window", "next_window"}, run: func(r Route) { a.runAction(r, actionNextWindow) }}
	zoom = barAction{icon: "maximize-2", label: "Enlarge", ids: []string{"prefix_fullscreen"}, run: a.enlargePane}
	shut = barAction{icon: "x", label: "Close pane", ids: []string{"close_window"}, run: a.closePane}
	return split, down, open, next, zoom, shut
}

func (a *App) prefixActions() []barAction {
	split, down, open, next, zoom, shut := a.paneActions()
	last := barAction{icon: "undo-2", label: "Last pane", ids: []string{"last_pane"}, run: a.goToLastPane}
	leave := barAction{icon: "log-out", label: "Detach", ids: []string{"prefix_detach"}, run: func(Route) { a.back() }}
	return []barAction{open, split, down, next, zoom, last, leave, shut}
}

func (a *App) prefixPage(r Route) menuPage {
	a.readPrefix(r.Machine)
	c := menuPage{title: "Prefix", line: "What the keys after the prefix do", tiles: a.prefixActions(), letters: true, at: r}
	if leader := a.term.bar.prefixes[r.Machine].Leader; leader != "" {
		c.add(menuRow{icon: "command", name: "Send " + chordName(leader), run: func() { a.pressNamed(r, "send:"+leader) }})
	}
	return c
}

func (a *App) keyActions(entry string) []barAction {
	var out []barAction
	for _, k := range moreKeys[entry] {
		out = append(out, barAction{chord: k.chord(), label: k.words, note: k.note, run: func(r Route) {
			for _, name := range k.keys {
				a.pressNamed(r, "send:"+name)
			}
		}})
	}
	return out
}

func (a *App) goToLastPane(r Route) {
	if l := a.term.last; l != nil && l.key() != r.key() {
		a.Open(*l, true)
		return
	}
	a.say("There is no last pane yet.", nil)
}

// tilesFor is the form that gives each name its whole width.
func tilesFor(acts []barAction, width, scale float32, letters bool) trayForm {
	if width <= 0 || len(acts) == 0 {
		return trayForm{}
	}
	n := len(acts)
	ways := []int{n, 4}
	if n%3 == 0 {
		ways = []int{n, 3}
	}
	for _, per := range ways {
		if per <= n && per > 2 && (width-float32(per-1)*tileGap)/float32(per) >= tileNeed*scale {
			return trayForm{per: per, high: tileOver(scale)}
		}
	}
	form := trayForm{per: 1, beside: true, high: max(48, tileFont.Line*scale+22), side: 22*grownIcon(scale) + 10 + 2*tileSide}
	words := float32(tileWords)
	if acts[0].chord != "" {
		words, form.side = keyWords, chordWide*font.Section.Size*scale+10+2*tileSide
	} else if letters {
		form.side += 5 + font.Small.Size*scale
	}
	if n > 1 && (width-tileGap)/2-form.side >= words*tileFont.Size*scale*tileLeast {
		form.per = 2
		return form
	}
	for _, per := range []int{3, 2} {
		if acts[0].chord == "" && per <= n && (width-float32(per-1)*tileGap)/float32(per) >= tileNeed*scale {
			return trayForm{per: per, high: tileOver(scale)}
		}
	}
	return form
}

// tilesInRoom is one row with the actions that a person needs most, and More. A
// device that stands on the table gets each row that has room under its fold.
func (b *barView) tilesInRoom(acts []barAction, width, scale float32) trayForm {
	form := tilesInRow(acts, width, scale)
	if form.first == 0 || !b.a.halfFolded() {
		return form
	}
	fold := b.a.lay.Get().First
	rows := int((b.keysTop() - fold.Y - fold.H - 2*tilePad + tileGap) / (form.high + tileGap))
	form.first = min(form.per*max(1, rows), len(acts)+1) - 1
	return form
}

// tilesInRow is one row with the actions that a person needs most, and More.
func tilesInRow(acts []barAction, width, scale float32) trayForm {
	form := trayForm{high: tileOver(scale)}
	fits := int((width + tileGap) / (tileNeed*scale + tileGap))
	if fits >= len(acts) {
		form.per = len(acts)
		return form
	}
	short := 0
	for _, x := range acts {
		if x.short {
			short++
		}
	}
	form.per = max(2, min(fits, short+1))
	form.first = form.per - 1
	return form
}

func grownIcon(scale float32) float32 { return min(max(scale, 1), 1.5) }

func tileOver(scale float32) float32 {
	return max(tileHigh, 22*grownIcon(scale)+6+tileFont.Line*scale+15)
}

func (f trayForm) rows(n int) int {
	if f.per == 0 {
		return 1
	}
	if f.first > 0 {
		n = f.first + 1
	}
	return (n + f.per - 1) / f.per
}

func (f trayForm) height(n int) float32 {
	r := float32(f.rows(n))
	return r*f.high + (r-1)*tileGap
}

func tileGrid(form trayForm, n int, draw func(i int)) {
	column(s.Gap(tileGap)).Children(func() {
		for from := 0; from < n; from += form.per {
			row(s.Align(s.Stretch), s.Gap(tileGap), s.Height(form.high), s.NoShrink(true)).Children(func() {
				for i := from; i < from+form.per; i++ {
					if i < n {
						draw(i)
						continue
					}
					ui.Box().Style(s.Grow(1), s.Basis(0))
				}
			})
		}
	})
}

// tile is an action: an icon over its name, without a box of its own.
func (a *App) tile(act barAction, form trayForm, letters bool, machine string, fn func()) ui.Element {
	el := tap(act.name(), fn).Style(s.Direction(s.Vertical), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(5), s.Radius(14), s.Align(s.Center), s.Justify(s.Center))
	if act.chord != "" {
		el.Description(strings.TrimSpace(act.label + ". " + act.note))
	}
	if form.beside {
		el.Style(s.Direction(s.Horizontal), s.Justify(s.Start), s.Gap(10), s.PaddingX(tileSide))
	}
	size, scale := el.Size(), textScale()
	letter := func() string {
		a.on()
		return a.term.bar.prefixes[machine].key(act.ids)
	}
	return el.Children(func() {
		row(s.Gap(5), s.NoShrink(true)).Children(func() {
			if act.chord != "" {
				txt(act.chord, font.Section, tone.Text).Style(s.NoWrap(true))
			} else {
				Icon(act.icon, 22, tone.Text)
			}
			if letters {
				ui.Show(func() bool { return letter() != "" }, func() { mono(letter, font.Small, tone.Text3) })
			}
		})
		txt(act.label, tileFont, tone.Text2).Style(s.NoWrap(true), s.FontSize(func() float32 {
			full, wide := tileFont.Size*scale(), size.Get().Width
			if wide <= 0 {
				return full
			}
			room, words := wide-tileGap, float32(tileWords)
			if form.beside {
				room = wide - form.side
			}
			if act.chord != "" {
				words = keyWords
			}
			return min(full, room/words)
		}))
	})
}

// plan is the tray t in the room that the window has.
func (b *barView) plan(t tray) trayBox {
	n := trayBox{tray: t}
	acts, width, scale := b.acts(t), b.size.Get().Width-2*tilePad, b.scale()
	if len(acts) == 0 || width <= 0 {
		return n
	}
	n.form = tilesFor(acts, width, scale, t.kind == kindPrefix)
	n.h = n.form.height(len(acts)) + 2*tilePad
	if t.kind != kindActions {
		n.h += b.headHigh(scale)
	}
	if b.tight(n) && t.kind == kindActions {
		n.form = b.tilesInRoom(acts, width, scale)
		n.h = n.form.height(len(acts)) + 2*tilePad
	}
	n.top = b.keysTop() - n.h
	return n
}

func (b *barView) headHigh(scale float32) float32 { return max(trayHead, font.Header.Line*scale+16) }

// tight says that n leaves too few lines of the pane.
func (b *barView) tight(n trayBox) bool {
	if b.a.halfFolded() {
		first := b.a.lay.Get().First
		return b.keysTop()-n.h < first.Y+first.H
	}
	return b.keysTop()-n.h-b.paneTop() < trayLines*termSize*termLine+termPad
}

func (b *barView) keysTop() float32 {
	return b.win.Get().Height - b.safe.Get().Bottom - panelUnder - b.size.Get().Height
}

func (b *barView) paneTop() float32 {
	if v := b.a.viewIn(b.at.Get().Route); v != nil && v.layer.Size().Get().Height > 0 {
		return v.layer.LayoutBounds().Y + b.a.covered(b.at.Get().Route)
	}
	return b.safe.Get().Top
}

func (b *barView) acts(t tray) []barAction {
	if t == b.actionsFor {
		return b.actions
	}
	switch t.kind {
	case kindActions:
		b.actions = b.a.trayActions()
	case kindPrefix:
		b.actions = b.a.prefixActions()
	case kindKeys:
		b.actions = b.a.keyActions(t.entry)
	default:
		return nil
	}
	b.actionsFor = t
	return b.actions
}

// open shows t over the keys. Where it leaves too little of the pane, it is a
// page of the sheet.
func (b *barView) open(t tray) {
	a, r := b.a, b.route()
	if a.term.bar.tray.Peek() == t {
		a.shutTray()
		return
	}
	if p := a.openOf(r); p != nil {
		p.Used()
	}
	if t.kind == kindPrefix {
		a.readPrefix(r.Machine)
	}
	if t.kind != kindActions && ui.Untrack(func() bool { return b.tight(b.plan(t)) }) {
		b.asPage(t)
		return
	}
	a.term.bar.tray.Set(t)
}

// asPage shows t in the sheet.
func (b *barView) asPage(t tray) {
	a, r := b.a, b.route()
	a.shutTray()
	a.openMenu(func() menuPage {
		if t.kind == kindPrefix {
			return a.prefixPage(r)
		}
		return menuPage{title: keyNames[t.entry], line: "Keys that go with it", tiles: a.keyActions(t.entry), at: r}
	})
}

func (b *barView) openTray() {
	a := b.a
	ui.Shortcut(0, ui.KeyBack, a.shutTray)
	ui.OnCleanup(func() { b.takes(func(n *barSize) { n.tray = 0 }) })
	b.liftPane(b.box)
	ui.Watch(func() bool { n := b.box.Get(); return n.kind > kindActions && b.tight(n) }, func(now, _ bool) {
		if now {
			b.asPage(a.term.bar.tray.Peek())
		}
	})
	ui.Watch(func() float32 { return b.box.Get().h }, func(h, _ float32) { b.takes(func(n *barSize) { n.tray = h }) })
}

// trayFace is what the tray shows. It stands still while the panel rises over it
// and goes down again, so that no action shows outside of the panel.
func (b *barView) trayFace() {
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(panelEdge), s.Right(panelEdge), s.Bottom(func() float32 { return panelUnder + b.size.Get().Height }),
		s.Height(func() s.Length { return s.Px(b.grow()) }), s.Overflow(s.Clip)).Children(b.trayBody)
}

func (b *barView) trayBody() {
	column(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(func() s.Length { return s.Px(b.shows.Get().h) }), s.Padding(tilePad)).Children(func() {
		type shape struct {
			tray
			form trayForm
		}
		ui.DynamicOn(func() shape { n := b.shows.Get(); return shape{n.tray, n.form} }, func(n shape) {
			switch n.kind {
			case kindPrefix:
				b.trayTop("Prefix", b.sendPrefix)
			case kindKeys:
				b.trayTop(keyNames[n.entry], func() {})
			}
			b.trayTiles(n.tray, n.form)
		})
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(0), s.Height(1), s.Background(tone.Line))
	})
}

func (b *barView) trayTiles(t tray, form trayForm) {
	a, acts := b.a, b.acts(t)
	if form.per == 0 {
		return
	}
	if form.first > 0 {
		few := slices.Clone(acts[:form.first])
		if form.first < form.per {
			few = few[:0]
			for _, x := range acts {
				if x.short && len(few) < form.first {
					few = append(few, x)
				}
			}
		}
		acts = append(few, barAction{icon: "ellipsis", label: "More", full: "More actions", run: func(r Route) { a.openMoreActions(r) }})
	}
	tileGrid(form, len(acts), func(i int) {
		act := acts[i]
		a.tile(act, form, t.kind == kindPrefix, b.route().Machine, func() {
			if a.term.bar.tray.Peek() == trayShut {
				return
			}
			if act.step != nil {
				b.open(trayPrefix)
				return
			}
			r := b.route()
			a.shutTray()
			act.run(r)
		}).PressKey(func() string { return b.route().key() })
	})
}

func (b *barView) liftPane(box *ui.Memo[trayBox]) {
	a := b.a
	r := b.route()
	covers := false
	set := func(h float32) {
		n := trayLift{key: r.key(), h: h}
		if a.term.bar.lift.Peek() != n {
			a.term.bar.lift.Set(n)
			if p := a.openOf(r); p != nil {
				p.repaint()
			}
		}
	}
	ui.OnCleanup(func() { set(0) })
	v := a.viewIn(r)
	if v == nil {
		return
	}
	lift := func(now trayBox) {
		layer, k := v.layer.LayoutBounds(), v.ps.caret
		if layer.H == 0 || now.kind == kindShut {
			return
		}
		if !covers {
			covers = v.box.Bounds().Y+k.Y+k.H > now.top
		}
		if !covers {
			return
		}
		set(max(0, min(layer.Y+layer.H-now.top+panelTop, layer.H-3*termSize*termLine)))
	}
	ui.Watch(box.Get, func(now, _ trayBox) { lift(now) })
	ui.AfterFrame(func() { lift(box.Peek()) })
}

// trayTop is the title of a tray that another one leads to.
func (b *barView) trayTop(title string, end func()) {
	row(s.Height(func() s.Length { return s.Px(b.headHigh(b.scale())) }), s.NoShrink(true), s.Gap(2)).Children(func() {
		tap("Back to the actions", func() { b.open(trayActions) }).Style(s.Size(s.Px(trayHead)), s.Radius(trayHead/2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 20, tone.Text)
		})
		line(title, font.Header, tone.Text).Style(s.Grow(1), s.Basis(0))
		end()
	})
}

func (b *barView) sendPrefix() {
	a := b.a
	leader := func() string {
		a.on()
		return a.term.bar.prefixes[b.at.Get().Machine].Leader
	}
	ui.Show(func() bool { return leader() != "" }, func() {
		words := func() string { return "Send " + chordName(leader()) }
		tap(words, func() {
			set := a.term.bar.prefixes[b.route().Machine]
			a.shutTray()
			a.pressNamed(b.route(), "send:"+set.Leader)
		}).Style(s.MinHeight(trayHead), s.PaddingX(14), s.Radius(14), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			line(words, font.Section, tone.Accent)
		})
	})
}
