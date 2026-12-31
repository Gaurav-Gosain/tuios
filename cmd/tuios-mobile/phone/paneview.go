package phone

import (
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type paneState struct {
	grow, look, roomy    bool
	rtl                  []rtlSpan
	keyText              string
	panX                 float32
	cursorX, cursorY     int
	following, overflowX bool
	visibleCols          float32
	hand                 hand
	view                 viewport
	scroll               paneScroll
	step                 wheelStep
	turn                 float32
	ends                 int
	ticked               time.Time
	gridSize, gridScale  float32
	cellW, cellH         float32
	cols, rows           int
	shownFrom, shownTo   int
	offX, offY           float32
	caret                ui.Rect
	pressCell            [2]int
	pressOnly            bool
	fitCols, fitRows     int
	grown                float32
	paste                *ui.Point
}

type paneView struct {
	a      *App
	r      Route
	p      *openPane
	c      *ui.Context
	win    ui.Reader[ui.Size]
	chosen func() bool
	alone  func() bool

	layer, box, keys ui.Element
	ps               paneState
	faces            faces
	dark, dressed    bool
	pane             s.Color
	compose          string
	touched          time.Time
	wasChosen, on    bool
	link             string
	shown            paneTools
	tools            *ui.Signal[paneTools]
	find             paneFind
	over, notices    ui.Element
	room             ui.Reader[ui.Insets]
	ahead            func() (w, h float32)
	slides           func() bool
}

func (a *App) paneView(r Route, chosen, alone func() bool) ui.Element {
	return column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0)).Children(func() { a.newPaneView(r, chosen, alone) })
}

func (a *App) newPaneView(r Route, chosen, alone func() bool) *paneView {
	v := &paneView{a: a, r: r, p: a.pane(r), c: ui.Current(), win: ui.Current().Size(), chosen: chosen, alone: alone, tools: ui.NewSignal(paneTools{}), find: newPaneFind()}
	v.ps.grown = 1
	v.room = v.c.SafeArea()
	v.p.show(v)
	ui.OnCleanup(func() {
		v.typing(false)
		v.faces.shaped = nil
		v.p.hide(v)
	})
	v.over = v.bars()
	v.layer = ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip), s.Position(s.Relative), columnStyle, s.Background(v.ground), s.PaddingBottom(func() float32 { return a.lifted(v.r) }))
	v.layer.Children(func() {
		v.box = ui.Box().Style(s.Grow(1), s.Basis(0), s.Overflow(s.Clip)).Focusable().FocusRing(false).KeepFocus().
			Label(func() string { return v.name() }).Role(ui.RoleTextField).AccessSelected(chosen).Multiline(true).ReadOnly(true).AccessText(v.read).
			Draw(v.draw).OnTouch(v.touch).OnPinch(v.pinch).OnLongPress(v.longPress).OnPointer(v.pointer).OnPointerMove(v.hover).OnScroll(v.wheelTurn).
			OnKey(func(ev ui.KeyEvent) bool { return v.key(ev, false) }).ObserveInput(v.observe)
		v.notices = v.inputNotices(false)
		v.keys = ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).PassThrough(true).FocusRing(false).AccessHidden(true).TabStop(false).
			TextClient(v).OnKey(func(ev ui.KeyEvent) bool { return v.key(ev, true) }).OnFocus(v.typing)
		v.overlays()
	}).ContextMenu(func(m *ui.Menu) {
		menuLook(m)
		a.pressMenu(v.r).menu(m)
	})
	v.follow()
	return v
}

func (v *paneView) name() string {
	v.a.on()
	return "Terminal " + v.a.paneName(v.r)
}

func (v *paneView) read(t *ui.AccessText) {
	t.Value = frameText(v.p.Term().Frame(), v.ps.shownFrom, v.ps.shownTo)
}

func (v *paneView) follow() {
	a := v.a
	in := v.box.InView(ui.InViewOptions{})
	type looks struct {
		look, fits, wide, alone bool
		scale                   float32
	}
	ui.Watch(func() looks {
		a.on()
		return looks{a.viewOnly(v.r.Machine), a.fits(v.r.key()), a.wide(), v.alone(), a.term.scale.Get()}
	}, func(now, _ looks) {
		v.ps.look = now.look
		v.ps.grow = now.wide && now.alone && (!now.fits || now.look)
		v.ps.roomy = now.wide && now.alone && !v.ps.grow
		if !v.ps.grow {
			v.ps.grown = 1
		}
		if now.look && v.keys.Focused() {
			v.focus()
		}
		v.box.Repaint()
	})
	ui.Watch(func() float32 { return a.covered(v.r) }, func(_, _ float32) { v.box.Repaint() })
	ui.Watch(in.Get, func(on, was bool) {
		v.on = on
		switch {
		case on && a.inUse():
			v.p.Used()
		case !on && was && !v.p.seen():
			v.p.Fit(0, 0)
		}
		if on {
			v.box.Repaint()
		}
	})
	handed := func() bool {
		return v.up() && (a.term.typing != nil || a.now().Sub(a.term.handed) < handTime)
	}
	ui.Watch(func() bool { return v.chosen() && (in.Get() || handed()) }, func(on, _ bool) {
		v.box.Repaint()
		if !on {
			return
		}
		a.remember(v.r)
		switch t := a.term.typing; {
		case t == v:
		case (provisional(v.r.Window) || handed()) && !v.ps.look:
			v.keys.Focus(ui.FocusOptions{PreventScroll: true})
		case t != nil || !v.c.FocusTakesText():
			v.focus()
		}
	})
}

func (v *paneView) focus() {
	v.box.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
}

func (v *paneView) write() {
	if v.ps.look {
		v.focus()
		return
	}
	full := ui.FocusOptions{PreventScroll: true, NoRing: true}
	if v.keys.Focused() && !v.up() {
		v.box.Focus(full)
		v.c.After(50*time.Millisecond, func() { v.keys.Focus(full) })
		return
	}
	v.keys.Focus(full)
}

func (v *paneView) up() bool { return ui.Untrack(v.a.keyboardUp) }

func (v *paneView) typing(on bool) {
	switch t := v.a.term; {
	case on:
		t.typing, t.handed, t.taken = v, time.Time{}, v.a.now()
	case t.typing == v:
		t.typing = nil
		if v.room.Peek().Bottom >= keyboardRoom {
			t.handed = v.a.now()
		}
	}
}

func (v *paneView) draw(pt *ui.Painter, rect ui.Rect) {
	t, ps := v.p.Term(), &v.ps
	if dark, pane := pt.Theme().Dark, pt.Theme().Resolve(tone.Pane); !v.dressed || dark != v.dark || pane != v.pane {
		v.dark, v.pane, v.dressed = dark, pane, true
		t.SetPalette(panePalette(dark, pane))
	}
	ps.live(t)
	v.tick(pt, rect)
	f := t.Frame()
	v.paint(pt, rect, f)
	switch {
	case v.slides != nil && v.slides():
	case v.a.fits(v.r.key()) && !ps.look:
		fitTo(v.p, ps)
	default:
		v.p.Fit(0, 0)
	}
	if now := v.toolsOf(rect, f); now != v.shown {
		v.shown = now
		v.c.Post(func() { v.tools.Set(v.shown) })
	}
}

func (v *paneView) send(b []byte) {
	if len(b) > 0 && !v.ps.look {
		v.ps.follow(v.p.Term())
		v.p.Send(b)
		v.p.check()
		v.box.Repaint()
	}
}

func (v *paneView) key(ev ui.KeyEvent, text bool) bool {
	if ev.Mods&ui.Super != 0 || v.a.chordAction(ev) != "" {
		return false
	}
	t := v.p.Term()
	if ev.Mods == ui.Shift && (ev.Key == ui.KeyPageUp || ev.Key == ui.KeyPageDown || ev.Key == ui.KeyEnd) && !t.WheelMode().Alternate {
		ps := &v.ps
		ps.scroll = paneScroll{}
		ps.view.held, ps.view.part = false, 0
		rows := max(1, ps.shownTo-ps.shownFrom-1)
		switch ev.Key {
		case ui.KeyPageUp:
			t.ScrollBy(rows)
		case ui.KeyPageDown:
			t.ScrollBy(-rows)
		case ui.KeyEnd:
			ps.follow(t)
		}
		v.box.Repaint()
		return true
	}
	if k, ok := keyEvent(ev); ok {
		v.send(t.Key(k))
		return true
	}
	if text {
		return ev.Mods&(ui.Ctrl|ui.Alt) == 0 && (len(chordKeys[ev.Key]) == 1 || ev.Key == ui.KeySpace)
	}
	txt := keyText(ev)
	if txt == "" {
		return false
	}
	if v.a.snap.Keyboard && !v.ps.look && !v.keys.Focused() {
		v.keys.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
	}
	v.ps.keyText = txt
	v.say(txt)
	return true
}

func (v *paneView) observe(ev ui.InputEvent) {
	if ev.Kind != ui.InputText || !v.box.Focused() {
		return
	}
	was := v.ps.keyText
	v.ps.keyText = ""
	if ev.Text != "" && ev.Text != was && ev.Mods&(ui.Ctrl|ui.Super) == 0 {
		v.say(ev.Text)
	}
}

func (v *paneView) say(txt string) {
	if len(txt) > 1 && strings.ContainsAny(txt, "\r\n") {
		v.a.pasteTo(v.p, txt)
		return
	}
	if !v.a.prefixKey(v.r, txt) {
		v.send(v.p.Term().Text(txt))
	}
}

func (v *paneView) InsertText(txt string, _ bool, _, _ int) {
	v.compose = ""
	v.box.Repaint()
	switch txt {
	case "":
	case "\n":
		v.send(v.p.Term().Key(vt.KeyPressEvent{Code: vt.KeyEnter}))
	default:
		v.say(txt)
	}
}

func (v *paneView) Keyboard() (autocorrect, capitalize bool) { return false, false }

func (v *paneView) Compose(txt string, _ int, _ bool, _, _ int) {
	v.compose = txt
	if txt != "" {
		v.ps.follow(v.p.Term())
	}
	v.box.Repaint()
}

func (v *paneView) EndComposition() { v.Compose("", 0, false, 0, 0) }

func (v *paneView) TextInputState() ui.TextInputState {
	b, k := v.box.Bounds(), v.ps.caret
	return ui.TextInputState{Caret: ui.Rect{X: b.X + k.X, Y: b.Y + k.Y, W: k.W, H: k.H}, Multiline: true}
}

func (v *paneView) hover(x, y float32) {
	t := v.p.Term()
	if !t.WantsMouse() || t.Offset() != 0 {
		return
	}
	col, line := v.ps.cellAt(x, y)
	if b := t.Mouse(vt.MouseMotion{X: col, Y: line, Button: vt.MouseNone}); len(b) > 0 {
		v.p.Send(b)
	}
}

func (v *paneView) pointer(ev ui.PointerEvent) {
	if ev.Pointer == ui.PointerTouch {
		return
	}
	t, ps := v.p.Term(), &v.ps
	x, y := ps.cellAt(ev.X, ev.Y)
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 {
			return
		}
		v.p.Used()
		ps.paste, v.find.at, v.wasChosen = nil, nil, v.isChosen()
		switch {
		case t.WantsMouse():
			v.p.Send(t.Mouse(vt.MouseClick{X: x, Y: y, Button: vt.MouseLeft}))
		case ev.Clicks >= 2:
			t.SelectWord(t.PointAt(x, y))
		default:
			t.Select(t.PointAt(x, y))
			ps.pressCell, ps.pressOnly = [2]int{x, y}, true
		}
	case ui.PointerMove:
		if ev.Button == 0 && t.WantsMouse() {
			if b := t.Mouse(vt.MouseMotion{X: x, Y: y, Button: vt.MouseLeft}); len(b) > 0 {
				v.p.Send(b)
			}
			return
		}
		if ev.Button != 0 || !t.HasSelection() || ps.pressCell == [2]int{x, y} {
			return
		}
		ps.pressOnly = false
		t.Extend(t.PointAt(x, y))
	case ui.PointerRelease, ui.PointerCancel:
		click := ps.pressOnly
		if ps.pressOnly {
			ps.pressOnly = false
			t.ClearSelection()
		}
		if ev.Kind == ui.PointerRelease && ev.Button == 0 && t.WantsMouse() {
			v.p.Send(t.Mouse(vt.MouseRelease{X: x, Y: y, Button: vt.MouseLeft}))
			click = true
		}
		if click && !v.take() {
			v.write()
		}
	}
	v.box.Repaint()
}

func (v *paneView) isChosen() bool { return ui.Untrack(v.chosen) }

func (v *paneView) take() bool {
	if v.wasChosen {
		return false
	}
	v.a.choosePane(v.r)
	return true
}

func (v *paneView) wheelTurn(ev ui.ScrollEvent) bool {
	if len(v.ps.hand.fingers) > 0 || v.c.Now().Sub(v.touched) < afterTouch {
		return true
	}
	t, ps := v.p.Term(), &v.ps
	ps.scroll = paneScroll{}
	x, y := ps.cellAt(ev.X, ev.Y)
	ps.turn -= ev.DY / 18
	lines := int(ps.turn)
	ps.turn -= float32(lines)
	if b := t.Wheel(lines, x, y); len(b) > 0 {
		v.p.Send(b)
	}
	if ps.overflowX {
		ps.panX += ev.DX
	}
	v.p.Used()
	v.box.Repaint()
	return true
}

func keyText(ev ui.KeyEvent) string {
	if ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 {
		return ""
	}
	switch {
	case ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ:
		r := rune('a' + int(ev.Key-ui.KeyA))
		if ev.Mods&ui.Shift != 0 {
			r -= 'a' - 'A'
		}
		return string(r)
	case ev.Key >= ui.Key0 && ev.Key <= ui.Key9 && ev.Mods&ui.Shift == 0:
		return string(rune('0' + int(ev.Key-ui.Key0)))
	case ev.Key == ui.KeySpace:
		return " "
	}
	return ""
}

var uiKeys = map[ui.Key]rune{
	ui.KeyEnter: vt.KeyEnter, ui.KeyBackspace: vt.KeyBackspace, ui.KeyTab: vt.KeyTab, ui.KeyEscape: vt.KeyEscape,
	ui.KeyUp: vt.KeyUp, ui.KeyDown: vt.KeyDown, ui.KeyRight: vt.KeyRight, ui.KeyLeft: vt.KeyLeft,
	ui.KeyHome: vt.KeyHome, ui.KeyEnd: vt.KeyEnd, ui.KeyPageUp: vt.KeyPgUp, ui.KeyPageDown: vt.KeyPgDown,
	ui.KeyDelete: vt.KeyDelete, ui.KeyInsert: vt.KeyInsert,
	ui.KeyF1: vt.KeyF1, ui.KeyF2: vt.KeyF2, ui.KeyF3: vt.KeyF3, ui.KeyF4: vt.KeyF4, ui.KeyF5: vt.KeyF5, ui.KeyF6: vt.KeyF6,
	ui.KeyF7: vt.KeyF7, ui.KeyF8: vt.KeyF8, ui.KeyF9: vt.KeyF9, ui.KeyF10: vt.KeyF10, ui.KeyF11: vt.KeyF11, ui.KeyF12: vt.KeyF12,
}

func keyEvent(ev ui.KeyEvent) (vt.KeyPressEvent, bool) {
	var mod termview.Mods
	if ev.Mods&ui.Ctrl != 0 {
		mod |= termview.ModCtrl
	}
	if ev.Mods&ui.Alt != 0 {
		mod |= termview.ModAlt
	}
	if ev.Mods&ui.Shift != 0 {
		mod |= termview.ModShift
	}
	if code, ok := uiKeys[ev.Key]; ok {
		return vt.KeyPressEvent{Code: code, Mod: mod}, true
	}
	if ev.Mods&(ui.Ctrl|ui.Alt) != 0 {
		if name := chordKeys[ev.Key]; utf8.RuneCountInString(name) == 1 {
			return vt.KeyPressEvent{Code: rune(name[0]), Mod: mod}, true
		}
		if ev.Key == ui.KeySpace {
			return vt.KeyPressEvent{Code: vt.KeySpace, Mod: mod}, true
		}
	}
	return vt.KeyPressEvent{}, false
}

func frameText(f termview.Frame, from, to int) string {
	lines := f.Lines
	if to > 0 && to <= len(lines) && from >= 0 && from < to {
		lines = lines[from:to]
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		var row strings.Builder
		for _, run := range line.Runs {
			row.WriteString(run.Text)
		}
		rows[i] = strings.TrimRight(row.String(), " ")
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}
