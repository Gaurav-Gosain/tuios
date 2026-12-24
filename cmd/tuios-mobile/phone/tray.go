package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

const (
	trayGap   = 6
	trayPad   = 10
	trayWidth = 460
	tileGap   = 8
	trayHead  = 44
	tileWord  = 52
)

var tileFont = font.Section

type trayKind int

const (
	trayShut trayKind = iota
	trayActions
	trayPrefix
	trayArrows
)

type trayLift struct {
	key string
	h   float32
}

type trayForm struct {
	rows int
	list bool
}

type trayBox struct {
	kind      trayKind
	form      trayForm
	w, h      float32
	top, left float32
}

type barAction struct {
	icon, label string
	ids         []string
	run         func(Route)
}

func (a *App) shutTray() { a.term.bar.tray.Set(trayShut) }

func (a *App) showTray(kind trayKind, r Route) {
	if a.term.bar.tray.Peek() == kind {
		a.shutTray()
		return
	}
	if p := a.openOf(r); p != nil {
		p.Used()
	}
	if kind == trayPrefix {
		a.readPrefix(r.Machine)
	}
	a.term.bar.tray.Set(kind)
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

func (a *App) trayActions() []barAction {
	split, down, open, next, zoom, shut := a.paneActions()
	return []barAction{split, down, open, next, zoom,
		{icon: "clipboard-paste", label: "Paste", run: func(r Route) { a.runAction(r, actionPaste) }}, shut,
		{icon: "command", label: "Prefix", run: func(r Route) { a.showTray(trayPrefix, r) }}}
}

func (a *App) prefixActions() []barAction {
	split, down, open, next, zoom, shut := a.paneActions()
	last := barAction{icon: "undo-2", label: "Last pane", ids: []string{"last_pane"}, run: a.goToLastPane}
	leave := barAction{icon: "log-out", label: "Detach", ids: []string{"prefix_detach"}, run: func(Route) { a.back() }}
	return []barAction{split, down, open, next, zoom, last, leave, shut}
}

func (a *App) goToLastPane(r Route) {
	if l := a.term.last; l != nil && l.key() != r.key() {
		a.Open(*l, true)
		return
	}
	a.say("There is no last pane yet.", nil)
}

func (b *barView) openTray() {
	a, c := b.a, ui.Current()
	size, safe := c.Size(), c.SafeArea()
	narrow := func() bool { return !b.wide() || a.term.bar.tray.Get() == trayArrows }
	scale, label, key := textScale(), textSize(tileFont), textSize(keyFont)
	art := func() float32 { return 20 * min(max(scale(), 1), 1.5) }
	box := ui.NewMemo(func() trayBox {
		n := trayBox{kind: a.term.bar.tray.Get(), form: trayForm{rows: 2}}
		word := label() * tileFont.Line / tileFont.Size
		in, bar := safe.Get(), b.size.Get()
		n.w = bar.Width - barPad - b.end()
		tile := (n.w - 2*trayPad - 3*tileGap) / 4
		h, head := float32(68), float32(0)
		switch {
		case n.kind == trayArrows:
			h = max(52, key()*keyFont.Line/keyFont.Size+20)
		case narrow() && (scale() >= hugeText || tile < tileWord*scale()):
			n.form = trayForm{rows: 4, list: true}
			h = max(52, 2*word+12)
		case scale() >= largeText:
			h = art() + 6 + 2*word + 16
		default:
			h = max(h, art()+6+word+20)
		}
		if n.kind == trayPrefix {
			head = max(trayHead, word+16) + tileGap
		}
		keys := size.Get().Height - in.Bottom - bar.Height
		tall := func() float32 {
			r := float32(n.form.rows)
			return head + r*h + (r-1)*tileGap + 2*trayPad
		}
		if n.h = tall(); a.lay.Get().Short || keys-trayGap-n.h < in.Top+3*18 {
			n.form = trayForm{rows: 1}
			if n.kind != trayArrows && scale() >= largeText {
				h = art() + 6 + 2*word + 16
			}
			n.h = tall()
		}
		if !narrow() && n.form.rows > 1 {
			n.w = min(n.w, trayWidth*max(1, min(scale(), 1.4)))
		}
		n.top, n.left = keys-trayGap-n.h, bar.Width-b.end()-n.w
		return n
	})
	ui.Shortcut(0, ui.KeyBack, a.shutTray)
	b.liftPane(box)
	ui.Watch(func() float32 { return box.Get().h }, func(h, _ float32) { b.takes(func(n *barSize) { n.tray = h + trayGap }) })
	ui.OnCleanup(func() { b.takes(func(n *barSize) { n.tray = 0 }) })
	column(s.Position(s.Absolute), s.Right(b.end), s.Bottom(func() float32 { return b.size.Get().Height + trayGap }),
		s.Width(func() s.Length { return s.Px(box.Get().w) }), s.Height(func() s.Length { return s.Px(box.Get().h) }),
		s.Padding(trayPad), s.Gap(tileGap), s.Radius(appui.CardRadius), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 36, Spread: -6, Color: tone.Shadow}),
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Snappy}), s.Enter(s.Opacity(0), s.Y(6))).Children(func() {
		type shape struct {
			kind trayKind
			form trayForm
		}
		ui.DynamicOn(func() shape { n := box.Get(); return shape{n.kind, n.form} }, func(n shape) {
			switch n.kind {
			case trayActions:
				b.actionTiles(a.trayActions(), n.form, false)
			case trayPrefix:
				b.prefixHead()
				b.actionTiles(a.prefixActions(), n.form, true)
			case trayArrows:
				b.arrowTiles(n.form.rows)
			}
		})
	})
}

func (b *barView) liftPane(box *ui.Memo[trayBox]) {
	a := b.a
	r := b.route()
	covers, asked := false, false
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
	type at struct {
		box trayBox
		h   float32
	}
	room := v.layer.Size()
	ui.Watch(func() at { return at{box.Get(), room.Get().Height} }, func(now, _ at) {
		if now.h == 0 || now.box.kind == trayShut {
			return
		}
		layer, k := v.layer.LayoutBounds(), v.ps.caret
		if !asked {
			at := v.box.Bounds()
			asked, covers = true, at.X+k.X > now.box.left-24 && at.Y+k.Y+k.H > now.box.top
		}
		if !covers {
			return
		}
		set(max(0, min(layer.Y+layer.H-now.box.top+trayGap, layer.H-3*18)))
	})
}

func tiles(rows, n int, draw func(i int)) {
	if rows == 1 {
		row(s.Overflow(s.Scroll), s.Align(s.Stretch), s.Grow(1), s.Basis(0), s.Gap(tileGap)).Scrollbars(false).Children(func() {
			for i := range n {
				draw(i)
			}
		})
		return
	}
	per := (n + rows - 1) / rows
	for from := 0; from < n; from += per {
		row(s.Align(s.Stretch), s.Grow(1), s.Basis(0), s.Gap(tileGap)).Children(func() {
			for i := from; i < min(n, from+per); i++ {
				draw(i)
			}
		})
	}
}

func tileLook(least float32) s.Attr {
	return s.Of(s.Direction(s.Vertical), s.Grow(1), s.Basis(0), s.MinWidth(least), s.Gap(6), s.Radius(appui.PopoverRadius), s.Align(s.Center), s.Justify(s.Center), s.Background(tone.Fill))
}

func (b *barView) actionTiles(acts []barAction, form trayForm, letters bool) {
	a := b.a
	least := float32(0)
	if form.rows == 1 {
		least = 78
	}
	look, align := tileLook(least), s.TextAlign(s.Center)
	if form.list {
		align = s.Of(s.Grow(1), s.Basis(0))
		look = s.Of(look, s.Direction(s.Horizontal), s.Justify(s.Start), s.PaddingX(12), s.Gap(10))
	}
	tiles(form.rows, len(acts), func(i int) {
		act := acts[i]
		tap(act.label, func() {
			r := b.route()
			if act.label != "Prefix" {
				a.shutTray()
			}
			act.run(r)
		}).Style(look).Children(func() {
			Icon(act.icon, 20, tone.Text)
			txt(act.label, tileFont, tone.Text).Style(s.MaxLines(2), s.PaddingX(4), align)
			if !letters {
				return
			}
			letter := func() string {
				a.on()
				return a.term.bar.prefixes[b.at.Get().Machine].key(act.ids)
			}
			ui.Show(func() bool { return letter() != "" }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Right(5), s.MinWidth(20), s.MinHeight(20), s.PaddingX(5), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(tone.Fill2)).Children(func() {
					mono(letter, font.Tab, tone.Text2)
				})
			})
		})
	})
}

func (b *barView) prefixHead() {
	a := b.a
	leader := func() string {
		a.on()
		return a.term.bar.prefixes[b.at.Get().Machine].Leader
	}
	row(s.MinHeight(trayHead), s.NoShrink(true), s.Gap(2)).Children(func() {
		tap("Back to the actions", func() { a.showTray(trayActions, b.route()) }).Style(s.Size(s.Px(trayHead)), s.Radius(trayHead/2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 20, tone.Text)
		})
		line("Prefix", font.Header, tone.Text).Style(s.Grow(1), s.Basis(0))
		ui.Show(func() bool { return leader() != "" }, func() {
			words := func() string { return "Send " + chordName(leader()) }
			tap(words, func() {
				set := a.term.bar.prefixes[b.route().Machine]
				a.shutTray()
				a.pressNamed(b.route(), "send:"+set.Leader)
			}).Style(s.MinHeight(trayHead), s.PaddingX(16), s.Radius(trayHead/2), s.Background(tone.Fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				line(words, tileFont, tone.Text)
			})
		})
	})
}

func (b *barView) arrowTiles(rows int) {
	keys := []string{"home", "up", "end", "pgup", "left", "down", "right", "pgdown"}
	tiles(rows, len(keys), func(i int) {
		k := keys[i]
		name := k
		if n, err := termview.ParseBarKey("send:" + k); err == nil {
			name = n.Label
		}
		repeats(tap(k, nil), arrowStep, func() { b.a.pressNamed(b.route(), "send:"+k) }).Style(tileLook(64)).Children(func() {
			if strings.HasPrefix(k, "pg") || k == "home" || k == "end" {
				txt(name, keyFont, tone.Text).Style(s.SingleLine(true))
				return
			}
			Icon("arrow-"+k, 20, tone.Text)
		})
	})
}
