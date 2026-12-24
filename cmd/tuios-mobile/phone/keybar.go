//go:build mygo0

package phone

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	keyHeight  = 44
	keyGap     = 5
	barPad     = 8
	barWide    = 840
	barMiddle  = 560
	lockWithin = 400 * time.Millisecond

	trayGap   = 6
	trayPad   = 10
	trayWidth = 460
	tileH     = 68
	tileGap   = 8
	trayHead  = 44

	arrowStart = 12
	arrowStop  = 6
	arrowStep  = 55 * time.Millisecond
)

type trayKind int

const (
	trayShut trayKind = iota
	trayActions
	trayPrefix
	trayArrows
)

type keyTray struct {
	kind          trayKind
	key           string
	top, left     float32
	lift          float32
	asked, covers bool
	narrow        bool
}

type arrowDrag struct {
	key     string
	finger  uint64
	dir     string
	next    time.Time
	dragged bool
}

type prefixSet struct {
	Leader string              `json:"leader"`
	Keys   map[string][]string `json:"prefix_keys"`
}

type barAction struct {
	icon, label string
	ids         []string
	run         func()
}

func (a *App) openTray(kind trayKind, r Route, narrow bool) {
	if a.tray.kind == kind {
		a.tray = keyTray{}
		return
	}
	lift, top, left := a.tray.lift, a.tray.top, a.tray.left
	a.tray = keyTray{kind: kind, key: r.key(), narrow: narrow, lift: lift, top: top, left: left}
	if kind == trayPrefix {
		a.readPrefix(r.Machine)
	}
}

func (k *keyTray) liftOf(key string) float32 {
	if k.kind == trayShut || k.key != key {
		return 0
	}
	return k.lift
}

func (k *keyTray) coverOf(key string, box, caret ui.Rect) {
	if k.kind == trayShut || k.key != key || k.asked || k.top == 0 {
		return
	}
	k.asked = true
	k.covers = k.narrow || box.X+caret.X > k.left-24 && box.Y+caret.Y+caret.H > k.top
}

func (a *App) liftTerm(c *ui.Context, key string, layer ui.Element) float32 {
	k := &a.tray
	if k.kind == trayShut || k.key != key {
		return 0
	}
	b := layer.LayoutBounds()
	want := float32(0)
	if k.covers && b.H > 0 {
		room := b.H + k.lift
		want = max(0, min(b.Y+room-k.top+trayGap, room-3*18))
	}
	if abs(want-k.lift) > 0.5 {
		k.lift = want
		c.Invalidate()
	}
	return k.lift
}

func (a *App) readPrefix(machine string) {
	go func() {
		var set prefixSet
		if err := a.B.Call(machine, "list-keys", nil, &set); err != nil || set.Leader == "" {
			return
		}
		a.pending <- func() { a.prefixes[machine] = set }
		a.redraw()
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

func (a *App) barAnswers(r Row) bool {
	return a.kbShown && a.barFor(Route{Machine: r.Machine}) && len(a.grantOf(r.Machine, "respond").Missing) == 0 && !a.tabletopOn() && appui.Answerable(r.Item) && !reviewFirst(r.Item) && !a.reviewingWorker(r)
}

func (a *App) detachPane() {
	a.tray = keyTray{}
	a.leavePage()
}

func (a *App) goToNextPane(r Route) {
	if t := a.top(); t != nil && t.Kind == routeSession {
		r = *t
	}
	a.runAction(r, actionNextWindow)
}

func (a *App) zoomPane(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	go func() {
		out, ok := a.do(r.Machine, "zoom-window", map[string]any{"session": r.Session, "window": r.Window}, "The zoom did not change")
		if !ok {
			return
		}
		if on, _ := out["zoomed"].(bool); on {
			a.Toast("The pane is zoomed on " + r.Machine + ".")
			return
		}
		a.Toast("The zoom is off on " + r.Machine + ".")
	}()
}

func (a *App) paneActions(r Route, zoom func()) (split, down, open, next, zoomed, shut barAction) {
	if zoom == nil {
		zoom = func() { a.zoomPane(r) }
	}
	split = barAction{icon: "columns-2", label: "Split right", ids: []string{"split_vertical"}, run: func() { go a.splitPane(r, "right") }}
	down = barAction{icon: "rows-2", label: "Split down", ids: []string{"split_horizontal"}, run: func() { go a.splitPane(r, "down") }}
	open = barAction{icon: "plus", label: "New pane", ids: []string{"new_window"}, run: func() { a.newPane(r.Machine, r.Session) }}
	next = barAction{icon: "chevrons-right", label: "Next pane", ids: []string{"prefix_next_window", "next_window"}, run: func() { a.goToNextPane(r) }}
	zoomed = barAction{icon: "maximize-2", label: "Zoom", ids: []string{"prefix_fullscreen"}, run: zoom}
	shut = barAction{icon: "x", label: "Close pane", ids: []string{"close_window"}, run: func() { a.closePane(r, r.Title) }}
	return split, down, open, next, zoomed, shut
}

func (a *App) prefixActions(r Route, zoom func()) []barAction {
	split, down, open, next, zoomed, shut := a.paneActions(r, zoom)
	prev := barAction{icon: "undo-2", label: "Last pane", ids: []string{"last_pane"}, run: func() {
		if l := a.lastPane; l != nil && l.key() != r.key() {
			a.openLastPane(*l)
			return
		}
		a.Toast("There is no last pane yet.")
	}}
	leave := barAction{icon: "log-out", label: "Detach", ids: []string{"prefix_detach"}, run: a.detachPane}
	return []barAction{split, down, open, next, zoomed, prev, leave, shut}
}

func (a *App) prefixKey(r Route, text string) bool {
	if a.tray.kind != trayPrefix || a.tray.key != r.key() {
		return false
	}
	set, ok := a.prefixes[r.Machine]
	if !ok {
		return false
	}
	ch, _ := utf8.DecodeRuneInString(text)
	name := string(ch)
	if name == " " {
		name = "space"
	}
	zoom := a.zoomIn
	a.tray = keyTray{}
	for _, act := range a.prefixActions(r, zoom) {
		for _, id := range act.ids {
			if slices.Contains(set.Keys[id], name) {
				act.run()
				return true
			}
		}
	}
	a.Toast("The app has no action for " + name + " after the prefix.")
	return true
}

func (a *App) pressKey(p Pane, r Route, k termview.BarKey) {
	t := p.Term()
	p.Used()
	a.focusTerm = r.key()
	if k.Kind == termview.LatchMod {
		a.pressMod(t, k.Mod)
		return
	}
	send, action := t.Press(k)
	if len(send) > 0 {
		t.ScrollToBottom()
		p.Send(send)
	}
	a.runAction(r, action)
}

func (a *App) pressMod(t *termview.Term, m termview.Mods) {
	now := a.now()
	switch {
	case t.Locked()&m != 0:
		t.Lock(m, false)
	case t.Latched()&m != 0 && a.modTap == m && now.Sub(a.modAt) < lockWithin:
		t.Lock(m, true)
	default:
		t.Latch(m)
	}
	a.modTap, a.modAt = m, now
}

func (a *App) pressNamed(p Pane, r Route, entry string) {
	if k, err := termview.ParseBarKey(entry); err == nil {
		a.pressKey(p, r, k)
	}
}

func arrowEntry(k termview.BarKey) bool {
	switch k.Entry {
	case "send:up", "send:down", "send:left", "send:right":
		return true
	}
	return false
}

func barLabel(k termview.BarKey) string {
	switch k.Entry {
	case "gui_inbox":
		return "Inbox"
	case "send:ctrl+c":
		return "^C"
	}
	return k.Label
}

func (a *App) keyBar(c *ui.Context, s *Style, p Pane, r Route, zoom func()) {
	a.zoomIn = zoom
	if a.tray.kind != trayShut && a.tray.key != r.key() {
		a.tray = keyTray{}
	}
	bar := ui.Column(c.Key("keybar")).Shrink(0).KeepFocus()
	b := bar.LayoutBounds()
	if b.W == 0 {
		c.Invalidate()
	}
	ag, it := a.agentOf(r.Machine, r.Session, r.Window)
	row := Row{Machine: r.Machine, Agent: ag, Item: it, State: stateOf(ag)}
	asks := a.barAnswers(row)
	sig := "none"
	if asks {
		row.Since, sig = it.Since, askSig(row)
	}
	armed, swapped := a.surface(c, "bar-"+r.key(), sig)
	if sig != a.barSig {
		a.barAgain = asks && a.barSig != "" && a.barSig != "none"
		a.barSig = sig
	}
	swapped = swapped && a.barAgain
	end := float32(barPad)
	if a.lay.Regions > 1 {
		end = appui.PhoneMargin
	}
	bar.Children(func() {
		if asks {
			a.barQuestion(c, s, row, swapped)
		}
		ui.Row(c.Key("keys")).Height(appui.KeyBarHeight).Padding(0, end, 0, barPad).Gap(keyGap).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.barKeys(c, s, p, r, row, b.W, asks, armed)
		})
		if a.tray.kind != trayShut {
			a.onBack("tray", func() { a.tray = keyTray{} })
			a.drawTray(c, s, p, r, zoom, b)
		}
	})
}

func (a *App) barQuestion(c *ui.Context, s *Style, r Row, swapped bool) {
	title, cmd := Decision(r.Item)
	ui.Column(c.Key("question")).Padding(8, 16, 4, 16).Gap(4).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Shrink(0)
			s.Txt(c, title, fontNav, s.Text).SingleLine().Ellipsis("...").Shrink(1)
		})
		if cmd != "" {
			s.Mono(c, cmd, appui.Font{Size: 13, Line: 18, Weight: 400}, s.Text2).Wrap().MaxLines(cardLines)
		}
		a.askState(c, s, r, a.askOf(r), swapped)
	})
}

func keyFace(c *ui.Context, s *Style, id, label string, width float32, on bool) (ui.Element, ui.Color) {
	bg, fg := s.Fill, s.Text
	if on {
		bg, fg = s.PrimBg, s.PrimFg
	}
	b := ui.ButtonBase(c.Key(id)).Row().Height(keyHeight).MinWidth(width).PaddingX(8).Gap(7).Shrink(0).Radius(appui.KeyRadius).Center().Background(bg).Label(label)
	switch {
	case b.Pressed() && on:
		b.Opacity(0.8)
	case b.Pressed():
		b.Background(s.Fill2)
	}
	return b, fg
}

func (a *App) barKeys(c *ui.Context, s *Style, p Pane, r Route, row Row, width float32, asks, armed bool) {
	t := p.Term()
	wide, middle := width >= barWide, width >= barMiddle
	kw := float32(keyHeight)
	if wide {
		kw = 58
	}
	font := fontKey
	font.Size = 15
	draw := func(k termview.BarKey) ui.Element {
		on := k.Kind == termview.LatchMod && t.Latched()&k.Mod != 0
		locked := on && t.Locked()&k.Mod != 0
		label := barLabel(k)
		b, fg := keyFace(c, s, "k-"+k.Entry, label, kw, on)
		b.Children(func() {
			f := font
			if on {
				f.Weight = 600
			}
			s.Txt(c, label, f, fg).SingleLine()
			if locked {
				ui.Box(c.Key("lock")).Absolute().Left(12).Right(12).Bottom(6).Height(3).Radius(1.5).Background(fg)
			}
		})
		if locked {
			b.Description("Locked")
		}
		if b.Clicked() {
			a.pressKey(p, r, k)
		}
		return b
	}
	keys := a.barOrder()
	agent := func() bool { return a.agentKeys(c, s, p, r, row, kw, wide || middle, asks, armed) }
	if wide {
		first := min(4, len(keys))
		for _, k := range keys[:first] {
			draw(k)
		}
		ui.Box(c.Key("line")).Size(1, 22).Shrink(0).Margin(0, 4).Background(s.Line2)
		agent()
		keys = keys[first:]
	} else if agent() && a.Set.KeyOrder == nil {
		if i := slices.IndexFunc(keys, func(k termview.BarKey) bool { return k.Entry == "send:esc" }); i == 0 && len(keys) > 3 {
			keys = slices.Insert(keys[1:], 3, keys[0])
		}
	}
	a.slideKeys(c, s, keys, draw)
	if middle {
		a.arrowKeys(c, s, p, r)
	} else {
		a.arrowKey(c, s, p, r, kw)
	}
	actions, fg := keyFace(c, s, "actions", "Actions", kw, a.tray.kind == trayActions || a.tray.kind == trayPrefix)
	if a.tray.kind != trayActions && a.tray.kind != trayPrefix {
		actions.Background(s.Fill2)
	}
	actions.Children(func() {
		Icon(c, "layout-grid", 20, fg).Shrink(0)
		if middle {
			s.Txt(c, "Actions", font, fg).SingleLine()
		}
	})
	if middle {
		actions.PaddingX(14)
	}
	if actions.Clicked() {
		p.Used()
		if a.tray.kind == trayPrefix {
			a.tray = keyTray{}
		} else {
			a.openTray(trayActions, r, !wide)
		}
	}
	kbd, fg := keyFace(c, s, "kbd", "Keyboard", kw, false)
	if !kbd.Pressed() {
		kbd.Background(s.Fill2)
	}
	kbd.Children(func() { Icon(c, "keyboard", 20, fg) })
	if kbd.Clicked() {
		p.Used()
		if a.kbShown && a.typing == r.key() {
			a.typing = ""
		} else {
			a.openKeyboard(c, r.key())
		}
	}
}

func (a *App) slideKeys(c *ui.Context, s *Style, keys []termview.BarKey, draw func(termview.BarKey) ui.Element) {
	ground := s.Ground
	if a.lay.Regions > 1 {
		ground = s.Pane
	}
	room := ui.Box(c.Key("slide")).Grow(1).Basis(0).MinWidth(0).Height(keyHeight)
	room.Children(func() {
		var last ui.Element
		ui.ScrollHorizontal(c.Key("more")).Scrollbars(false).Fill().Gap(keyGap).AlignItems(ui.Center).Children(func() {
			for _, k := range keys {
				last = draw(k)
			}
		})
		if len(keys) == 0 {
			return
		}
		if at, end := room.Bounds(), last.Bounds(); end.X+end.W > at.X+at.W+1 {
			clear := ground
			clear.A = 0
			ui.Box(c.Key("fade")).Absolute().Right(0).Top(0).Bottom(0).Width(10).Gradient(clear, ground, 90)
		}
	})
}

func (a *App) agentKeys(c *ui.Context, s *Style, p Pane, r Route, row Row, kw float32, words, asks, armed bool) bool {
	font := fontKey
	font.Size = 15
	key := func(id, label string, on, off bool, face func(fg ui.Color), run func()) {
		b, fg := keyFace(c, s, id, label, kw, on)
		b.Disabled(off).DimDisabled(off).Children(func() { face(fg) })
		if b.Clicked() && !off {
			run()
		}
	}
	word := func(label string) func(ui.Color) {
		return func(fg ui.Color) { s.Txt(c, label, font, fg).SingleLine() }
	}
	if asks {
		v := a.askOf(row)
		m := a.machineOf(row.Machine)
		off := !armed || v.flying != "" || v.done != "" || m == nil || !m.Up()
		key("reject-"+v.sig, "Reject", false, off, word("Reject"), func() { a.deny(row) })
		key("allow-"+v.sig, "Allow", true, off, word("Allow"), func() { a.allow(row) })
		return true
	}
	if row.Agent == nil || !steers(row.Agent) {
		return false
	}
	key("stop", "Stop", false, row.State != dc.AgentWorking || !armed, func(fg ui.Color) {
		ui.Box(c.Key("square")).Size(13, 13).Radius(3.5).Shrink(0).Background(s.Err)
		if words {
			s.Txt(c, "Stop", font, fg).SingleLine()
		}
	}, func() { a.pressNamed(p, r, "send:esc") })
	key("mode", "Mode", false, false, word("Mode"), func() { a.pressNamed(p, r, "send:shift+tab") })
	return true
}

func steers(ag *dc.Agent) bool {
	switch harnessName(ag.Harness) {
	case "claude", "codex", "gemini":
		return true
	}
	return false
}

func (a *App) arrowKeys(c *ui.Context, s *Style, p Pane, r Route) {
	ui.Row(c.Key("arrows")).Height(keyHeight).Shrink(0).Radius(appui.KeyRadius).Background(s.Fill2).AlignItems(ui.Center).PaddingX(4).Children(func() {
		for _, d := range []string{"left", "down", "up", "right"} {
			b := ui.ButtonBase(c.Key(d)).Size(46, keyHeight).Center().Radius(appui.KeyRadius).Label(d).Children(func() { Icon(c, "arrow-"+d, 18, s.Text) })
			s.press(b)
			a.repeatsEvery(c, b, "arrow-"+d, arrowStep, func() { a.pressNamed(p, r, "send:"+d) })
		}
	})
}

func (a *App) arrowKey(c *ui.Context, s *Style, p Pane, r Route, w float32) {
	on := a.tray.kind == trayArrows
	b, fg := keyFace(c, s, "arrows", "Arrows", w, on)
	if !on {
		b.Background(s.Fill2)
	}
	d := &a.arrows
	key := r.key()
	b.Children(func() {
		mid := w / 2
		ink := func(dir string) ui.Color {
			if d.key == key && d.dir == dir {
				return s.Accent
			}
			return fg
		}
		Icon(c, "chevron-up", 13, ink("up")).Absolute().Left(mid - 6.5).Top(4)
		Icon(c, "chevron-down", 13, ink("down")).Absolute().Left(mid - 6.5).Bottom(4)
		Icon(c, "chevron-left", 13, ink("left")).Absolute().Left(4).Top(15.5)
		Icon(c, "chevron-right", 13, ink("right")).Absolute().Right(4).Top(15.5)
	})
	for _, f := range b.Touches() {
		switch {
		case f.Phase == ui.TouchBegan:
			*d = arrowDrag{key: key, finger: f.ID}
		case d.key != key || d.finger != f.ID:
		case f.Phase == ui.TouchMoved:
			if d.turn(f.X-f.StartX, f.Y-f.StartY) {
				a.pressNamed(p, r, "send:"+d.dir)
				d.next = a.now().Add(holdWait)
			}
		case f.Phase == ui.TouchEnded || f.Phase == ui.TouchCanceled:
			d.dir = ""
		}
	}
	if d.key == key && d.dir != "" {
		now := a.now()
		if !now.Before(d.next) {
			a.pressNamed(p, r, "send:"+d.dir)
			d.next = now.Add(arrowStep)
			c.Invalidate()
		}
		c.After(d.next.Sub(now))
	}
	if b.Clicked() && !(d.key == key && d.dragged) {
		p.Used()
		a.openTray(trayArrows, r, true)
	}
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

func (a *App) drawTray(c *ui.Context, s *Style, p Pane, r Route, zoom func(), bar ui.Rect) {
	if bar.H == 0 {
		return
	}
	rows, h := 2, float32(tileH)
	if a.tray.kind == trayArrows {
		h = 52
	}
	head := float32(0)
	if a.tray.kind == trayPrefix {
		head = trayHead + tileGap
	}
	top, _, _, _ := c.SafeArea()
	tall := head + float32(rows)*h + float32(rows-1)*tileGap + 2*trayPad
	if bar.Y-trayGap-tall < top+3*18 {
		rows = 1
		tall = head + h + 2*trayPad
	}
	keysTop := bar.Y + bar.H - appui.KeyBarHeight
	a.tray.top = keysTop - trayGap - tall
	w := bar.W - 2*barPad
	if !a.tray.narrow && rows > 1 {
		w = min(w, trayWidth)
	}
	a.tray.left = bar.X + bar.W - barPad - w
	box := ui.Column(c.Key("tray")).Absolute().Right(barPad).Bottom(appui.KeyBarHeight+trayGap).Size(w, tall).Padding(trayPad).Gap(tileGap).
		Radius(appui.CardRadius).Background(s.Raised).Border(1, s.Line2).KeepFocus().
		Shadow(0, 12, 36, -6, ui.RGBA(0, 0, 0, shadowAlpha(s)+0.04)).
		Transition(ui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true, Enter: &ui.Motion{Y: 6}})
	box.Children(func() {
		if a.tray.kind == trayArrows {
			a.arrowTiles(c, s, p, r, rows)
			return
		}
		var acts []barAction
		var set prefixSet
		if a.tray.kind == trayPrefix {
			acts, set = a.prefixActions(r, zoom), a.prefixes[r.Machine]
			a.prefixHead(c, s, p, r, set)
		} else {
			split, down, open, next, zoomed, shut := a.paneActions(r, zoom)
			acts = []barAction{split, down, open, next, zoomed,
				{icon: "clipboard-paste", label: "Paste", run: func() { a.pasteInto(c, p) }}, shut,
				{icon: "command", label: "Prefix", run: func() { a.openTray(trayPrefix, r, a.tray.narrow) }}}
		}
		tiles(c, rows, len(acts), func(i int) {
			act := acts[i]
			if a.trayTile(c, s, act, set.key(act.ids)) {
				p.Used()
				if act.label != "Prefix" {
					a.tray = keyTray{}
				}
				act.run()
			}
		})
	})
}

func tiles(c *ui.Context, rows, n int, draw func(i int)) {
	if rows == 1 {
		ui.ScrollHorizontal(c.Key("tiles")).Scrollbars(false).Grow(1).Basis(0).Gap(tileGap).Children(func() {
			for i := range n {
				draw(i)
			}
		})
		return
	}
	per := (n + rows - 1) / rows
	for from := 0; from < n; from += per {
		ui.Row(c.Key(from)).Gap(tileGap).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
			for i := from; i < min(n, from+per); i++ {
				draw(i)
			}
		})
	}
}

func (a *App) trayTile(c *ui.Context, s *Style, act barAction, letter string) bool {
	b := ui.ButtonBase(c.Key("t-" + act.label)).Column().Grow(1).Basis(0).MinWidth(78).Radius(appui.PopoverRadius).Center().Gap(6).Background(s.Fill).Label(act.label)
	if b.Pressed() {
		b.Background(s.Fill2)
	}
	b.Children(func() {
		Icon(c, act.icon, 20, s.Text)
		s.Txt(c, act.label, appui.Font{Size: 12.5, Line: 16, Weight: 500}, s.Text).SingleLine()
		if letter != "" {
			ui.Box(c.Key("key")).Absolute().Top(5).Right(5).MinWidth(20).Height(20).PaddingX(5).Radius(6).Center().Background(s.Fill2).Children(func() {
				s.Mono(c, letter, appui.Font{Size: 12, Line: 16, Weight: 400}, s.Text2).SingleLine()
			})
		}
	})
	return b.Clicked()
}

func (a *App) prefixHead(c *ui.Context, s *Style, p Pane, r Route, set prefixSet) {
	ui.Row(c.Key("head")).Height(trayHead).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
		back := ui.ButtonBase(c.Key("back")).Size(trayHead, trayHead).Center().Radius(trayHead / 2).Label("Back to the actions").Children(func() { Icon(c, "chevron-left", 20, s.Text) })
		s.press(back)
		if back.Clicked() {
			a.openTray(trayActions, r, a.tray.narrow)
		}
		s.Txt(c, "Prefix", fontNav, s.Text).SingleLine().Grow(1).Basis(0)
		k, err := termview.ParseBarKey("send:" + set.Leader)
		if set.Leader == "" || err != nil {
			return
		}
		send := ui.ButtonBase(c.Key("send")).Height(trayHead).Center().Label("Send " + set.Leader).Children(func() {
			ui.Row(c).Height(36).PaddingX(14).Radius(18).Center().Background(s.Fill2).Children(func() {
				s.Txt(c, "Send "+chordName(set.Leader), s.Type.Section, s.Text).SingleLine()
			})
		})
		s.press(send)
		if send.Clicked() {
			a.tray = keyTray{}
			a.pressKey(p, r, k)
		}
	})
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

func (a *App) arrowTiles(c *ui.Context, s *Style, p Pane, r Route, rows int) {
	keys := []string{"home", "up", "end", "pgup", "left", "down", "right", "pgdown"}
	tiles(c, rows, len(keys), func(i int) {
		k := keys[i]
		b := ui.ButtonBase(c.Key("a-" + k)).Grow(1).Basis(0).MinWidth(64).Center().Radius(appui.PopoverRadius).Background(s.Fill).Label(k)
		if b.Pressed() {
			b.Background(s.Fill2)
		}
		b.Children(func() {
			if strings.HasPrefix(k, "pg") || k == "home" || k == "end" {
				s.Txt(c, strings.Replace(k, "down", "dn", 1), fontKey, s.Text).SingleLine()
				return
			}
			Icon(c, "arrow-"+k, 20, s.Text)
		})
		a.repeatsEvery(c, b, "tray-"+k, arrowStep, func() { a.pressNamed(p, r, "send:"+k) })
	})
}
