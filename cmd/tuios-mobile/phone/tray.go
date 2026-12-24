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
)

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

type trayBox struct {
	kind      trayKind
	rows      int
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
	box := ui.NewMemo(func() trayBox {
		n := trayBox{kind: a.term.bar.tray.Get(), rows: 2}
		h, head := float32(68), float32(0)
		if n.kind == trayArrows {
			h = 52
		}
		if n.kind == trayPrefix {
			head = trayHead + tileGap
		}
		in, bar := safe.Get(), b.size.Get().Width
		keys := size.Get().Height - in.Bottom - appui.KeyBarHeight
		n.h = head + 2*h + tileGap + 2*trayPad
		if keys-trayGap-n.h < in.Top+3*18 {
			n.rows, n.h = 1, head+h+2*trayPad
		}
		n.w = bar - barPad - b.end()
		if !narrow() && n.rows > 1 {
			n.w = min(n.w, trayWidth)
		}
		n.top, n.left = keys-trayGap-n.h, bar-b.end()-n.w
		return n
	})
	ui.Shortcut(0, ui.KeyBack, a.shutTray)
	b.liftPane(box)
	column(s.Position(s.Absolute), s.Right(b.end), s.Bottom(appui.KeyBarHeight+trayGap),
		s.Width(func() s.Length { return s.Px(box.Get().w) }), s.Height(func() s.Length { return s.Px(box.Get().h) }),
		s.Padding(trayPad), s.Gap(tileGap), s.Radius(appui.CardRadius), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 36, Spread: -6, Color: tone.Shadow}),
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Snappy}), s.Enter(s.Opacity(0), s.Y(6))).Children(func() {
		type shape struct {
			kind trayKind
			rows int
		}
		ui.DynamicOn(func() shape { n := box.Get(); return shape{n.kind, n.rows} }, func(n shape) {
			switch n.kind {
			case trayActions:
				b.actionTiles(a.trayActions(), n.rows, false)
			case trayPrefix:
				b.prefixHead()
				b.actionTiles(a.prefixActions(), n.rows, true)
			case trayArrows:
				b.arrowTiles(n.rows)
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

func (b *barView) actionTiles(acts []barAction, rows int, letters bool) {
	a := b.a
	tiles(rows, len(acts), func(i int) {
		act := acts[i]
		tap(act.label, func() {
			r := b.route()
			if act.label != "Prefix" {
				a.shutTray()
			}
			act.run(r)
		}).Style(tileLook(78)).Children(func() {
			Icon(act.icon, 20, tone.Text)
			line(act.label, appui.Font{Size: 12.5, Line: 16, Weight: 500}, tone.Text)
			if !letters {
				return
			}
			letter := func() string {
				a.on()
				return a.term.bar.prefixes[b.at.Get().Machine].key(act.ids)
			}
			ui.Show(func() bool { return letter() != "" }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Right(5), s.MinWidth(20), s.Height(20), s.PaddingX(5), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(tone.Fill2)).Children(func() {
					mono(letter, appui.Font{Size: 12, Line: 16, Weight: 400}, tone.Text2)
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
	row(s.Height(trayHead), s.NoShrink(true), s.Gap(2)).Children(func() {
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
			}).Style(s.Height(trayHead), s.PaddingX(16), s.Radius(trayHead/2), s.Background(tone.Fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				line(words, font.Section, tone.Text)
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
				line(name, keyFont, tone.Text)
				return
			}
			Icon("arrow-"+k, 20, tone.Text)
		})
	})
}
