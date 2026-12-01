package main

import (
	"log"
	"math"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/actions"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	quickAction = "quickTerminal.toggle"
	quickHeight = 0.4
	quickSlide  = 180 * time.Millisecond
)

type quickTerm struct {
	win         *mygo.Window
	shown       bool
	drop        bool
	session     string
	back        string
	creating    bool
	seen        string
	seenFocus   bool
	pane        string
	e           *termEntry
	ref         ui.Handle
	err         string
	keys, asked string
	slides      atomic.Int64
}

func (a *App) applyGlobalShortcuts() {
	q := &a.quick
	want := ""
	if a.ss.recording == "" {
		act, _ := actions.Find(quickAction)
		want = actions.Keys(act, a.set.Shortcuts)
	}
	if want == q.asked {
		return
	}
	q.asked = want
	if q.keys != "" {
		mygo.GlobalShortcut.Unregister(q.keys)
		q.keys = ""
	}
	if want == "" {
		return
	}
	if err := mygo.GlobalShortcut.Register(want, a.toggleQuick); err != nil {
		log.Println("kero: quick terminal:", err)
		a.toast(locales.ToastGlobalShortcutFailed(actions.Glyphs(want), err.Error()))
		return
	}
	q.keys = want
}

func (a *App) toggleQuick() {
	if a.quick.shown {
		a.hideQuick()
	} else {
		a.showQuick()
	}
}

func scratchPane(s *proto.Session) *proto.Pane {
	if s == nil {
		return nil
	}
	for i := range s.Scratch {
		if s.Scratch[i].ID == s.Focus {
			return &s.Scratch[i]
		}
	}
	return namedScratch(s, config.DefaultScratchName)
}

func namedScratch(s *proto.Session, name string) *proto.Pane {
	if s == nil {
		return nil
	}
	for i := range s.Scratch {
		if s.Scratch[i].ScratchName == name {
			return &s.Scratch[i]
		}
	}
	return nil
}

func scratchFocused(s *proto.Session) bool {
	if s == nil {
		return false
	}
	for _, p := range s.Scratch {
		if p.ID == s.Focus {
			return true
		}
	}
	return false
}

func (a *App) toggleScratch() {
	if a.quick.drop || scratchFocused(a.session(a.selected)) {
		a.hideDrop()
	} else {
		a.showDrop()
	}
}

func (a *App) showDrop() {
	q := &a.quick
	s := a.session(a.selected)
	if s == nil {
		a.toast(locales.ScratchNoSession())
		return
	}
	if q.shown {
		a.hideQuick()
	}
	q.drop, q.session = true, s.ID
	a.openScratch(s)
	a.holdScratch()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) hideDrop() {
	q := &a.quick
	s := a.session(q.session)
	if s == nil || s.ID != a.selected {
		s = a.session(a.selected)
	}
	if !q.drop && !scratchFocused(s) {
		return
	}
	q.drop = false
	a.leaveScratch(s)
	a.moveKeys("scratch")
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) openScratch(s *proto.Session) {
	q := &a.quick
	if !scratchFocused(s) {
		q.back = keysPane(a, s)
	}
	if p := scratchPane(s); p != nil {
		a.call(s.ID, "focus", proto.FocusParams{Session: s.ID, Pane: p.ID}, nil)
		return
	}
	if q.creating {
		return
	}
	dir, from := s.Pane.Dir, ""
	if p := s.PaneByID(a.backPane(s)); p != nil {
		dir, from = p.Dir, p.ID
	}
	q.creating = true
	a.call(s.ID, "scratch", proto.ScratchParams{Session: s.ID, Dir: dir, From: from}, func(err error) {
		if err != nil {
			q.creating = false
			q.drop = false
			a.hidePanel()
			a.toast(err.Error())
		}
	})
}

func (a *App) leaveScratch(s *proto.Session) {
	if !scratchFocused(s) {
		return
	}
	if back := a.backPane(s); back != "" {
		a.setFocus(s, back)
		return
	}
	a.call(s.ID, "workspace", proto.WorkspaceParams{Session: s.ID, Workspace: s.Workspace}, nil)
}

func (a *App) backPane(s *proto.Session) string {
	if s.PaneByID(a.quick.back) != nil {
		return a.quick.back
	}
	return keysPane(a, s)
}

func keysPane(a *App, s *proto.Session) string {
	if p := s.PaneByID(s.Focus); p != nil {
		return p.ID
	}
	return a.focusOf(s)
}

func (a *App) quickChanged() {
	q := &a.quick
	s := a.session(a.selected)
	f := scratchFocused(s)
	if s != nil && scratchPane(s) != nil {
		q.creating = false
	}
	switch {
	case s == nil || s.ID != q.seen:
		q.seen, q.seenFocus = "", f
		if s != nil {
			q.seen = s.ID
		}
		if !q.shown && q.drop != f {
			q.drop = f
			a.holdScratch()
		}
		if s != nil {
			q.session = s.ID
		}
	case f != q.seenFocus:
		q.seenFocus = f
		if !q.shown && q.drop != f {
			q.drop, q.session = f, s.ID
			a.holdScratch()
		}
	}
	if q.drop && scratchPane(s) == nil && !q.creating {
		q.drop = false
		a.moveKeys("scratch")
	}
	if q.shown {
		a.attachQuick()
	}
}

func (a *App) showQuick() {
	q := &a.quick
	if q.drop {
		q.drop = false
	}
	if q.win == nil {
		a.makeQuick()
	}
	q.err = ""
	if s := a.session(a.selected); s != nil {
		a.openScratch(s)
	}
	a.attachQuick()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	r := mygo.Rectangle{X: wa.X, Y: wa.Y, Width: wa.Width, Height: int(float64(wa.Height) * quickHeight)}
	q.shown = true
	q.ref.Focus()
	a.slideQuick(r, wa.Y-r.Height, wa.Y, nil)
	q.win.Show()
	q.win.Focus()
}

func (a *App) hideQuick() {
	if !a.quick.shown {
		return
	}
	a.hidePanel()
	a.leaveScratch(a.session(a.selected))
}

func (a *App) hidePanel() {
	q := &a.quick
	if !q.shown {
		return
	}
	q.shown = false
	r := q.win.Bounds()
	a.slideQuick(r, r.Y, r.Y-r.Height, q.win.Hide)
}

func (a *App) slideQuick(r mygo.Rectangle, from, to int, done func()) {
	q := &a.quick
	n := q.slides.Add(1)
	if mygo.Theme.Preferences().ReduceMotion {
		r.Y = to
		q.win.SetBounds(r)
		if done != nil {
			done()
		}
		return
	}
	r.Y = from
	q.win.SetBounds(r)
	start := time.Now()
	go func() {
		tick := time.NewTicker(time.Second / 120)
		defer tick.Stop()
		for range tick.C {
			if q.slides.Load() != n {
				return
			}
			p := min(float64(time.Since(start))/float64(quickSlide), 1)
			ease := 1 - (1-p)*(1-p)*(1-p)
			q.win.SetPosition(r.X, from+int(math.Round(float64(to-from)*ease)))
			if p == 1 {
				if done != nil {
					q.win.Update(func() {
						if q.slides.Load() == n {
							done()
						}
					})
				}
				return
			}
		}
	}()
}

func (a *App) makeQuick() {
	q := &a.quick
	q.win = mygo.NewWindow(inspectable(mygo.WindowOptions{
		Title:         locales.ActionQuickTerminal(),
		Panel:         true,
		Hidden:        true,
		Frameless:     true,
		DisableResize: true,
		Width:         960,
		Height:        400,
		Content:       ui.View(a.quickView),
	}))
	q.win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		a.hideQuick()
	})
	q.win.OnBlur(a.hideQuick)
}

func (a *App) attachQuick() {
	q := &a.quick
	s := a.session(a.selected)
	p := scratchPane(s)
	if p == nil {
		a.dropQuick()
		return
	}
	if q.e != nil && q.pane == p.ID && q.e.err == "" {
		return
	}
	a.dropQuick()
	e := &termEntry{started: time.Now()}
	q.e, q.pane = e, p.ID
	id := p.ID
	dialer := a.hostOf(s.ID).dialer()
	post := func(fn func()) {
		if q.win != nil {
			q.win.Update(fn)
		}
	}
	go func() {
		stream, err := client.AttachVia(dialer, id)
		if err != nil {
			post(func() {
				if q.e == e {
					e.err = err.Error()
				}
			})
			return
		}
		g := &gated{Stream: stream, ready: make(chan struct{}), app: a, pane: id}
		o := a.termOptions(id, g)
		o.ResizeByConn = true
		o.Transparent = false
		o.Padding = terminal.Padding{X: 16, Y: 10}
		o.OnCopy = nil
		term, err := terminal.New(o)
		if err != nil {
			stream.Close()
			post(func() {
				if q.e == e {
					e.err = err.Error()
				}
			})
			return
		}
		term.Resize(stream.Welcome.Cols, stream.Welcome.Rows)
		stream.OnResized = term.Resize
		close(g.ready)
		post(func() {
			if q.e != e {
				term.Close()
				stream.Close()
				return
			}
			e.term, e.stream = term, stream
			q.ref.Focus()
		})
		<-term.Done()
		post(func() {
			if q.e == e {
				a.dropQuick()
				a.hidePanel()
			}
		})
	}()
}

func (a *App) dropQuick() {
	q := &a.quick
	if q.e == nil {
		return
	}
	if q.e.term != nil {
		q.e.term.Close()
	}
	if q.e.stream != nil {
		q.e.stream.Close()
	}
	q.e, q.pane = nil, ""
}

func (a *App) quickView(c *ui.Context) {
	q := &a.quick
	a.looks()
	pal := paletteFor(c)
	c.Root().Background(lookFor(c).term.Background)
	switch {
	case q.e != nil && q.e.term != nil:
		terminal.View(c.Key("term"), q.e.term).Fill().Bind(&q.ref)
	case q.e != nil && q.e.err != "":
		a.message(c, pal, locales.PaneCantShow(), q.e.err, locales.CommonTryAgain(), func() {
			a.dropQuick()
			a.attachQuick()
		})
	case a.session(a.selected) == nil:
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, locales.ScratchNoSession()).FontSize(fsBody).TextColor(pal.textMuted)
		})
	default:
		ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c) })
	}
}

const (
	quickDropH   = 0.45
	quickDropMin = 180
)

func (a *App) dropView(c *ui.Context, pal *palette, stack ui.Element, h float32) {
	q := &a.quick
	p := scratchPane(a.session(q.session))
	k := stack.AnimateTo("scratch", b2f(q.drop), motionBase)
	if k <= 0 {
		return
	}
	dh := max(h*quickDropH, quickDropMin)
	shadow := float32(48)
	clip := ui.Box(c.Key("scratch-clip")).Absolute().Left(-shadow).Top(0).Right(-shadow).Height(dh + shadow).Clip().PassThrough()
	clip.Children(func() {
		a.dropPanel(c, pal, p, k, dh, shadow)
	})
}

func (a *App) dropPanel(c *ui.Context, pal *palette, p *proto.Pane, k, dh, shadow float32) {
	q := &a.quick
	title := locales.ScratchTerminal()
	if p != nil && p.ScratchName != config.DefaultScratchName && p.Title != "" {
		title = p.Title
	}
	panel := floating(ui.Column(c.Key("scratch")).Absolute().Left(shadow).Top(0).Right(shadow).Height(dh).Radius(rPane).Clip().
		Background(lookFor(c).term.Background).AlignItems(ui.Stretch).Label(title), pal)
	if k < 1 {
		panel.Cache().Translate(0, -(dh+shadow)*(1-k))
	}
	if !q.drop {
		panel.PassThrough()
	}
	panel.Children(func() {
		ui.Row(c.Key("scratch-head")).Height(headerH).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(0, 10, 0, 16).Children(func() {
			ui.Icon(c, terminalIcon).Size(14, 14).TextColor(pal.textMuted).Shrink(0)
			ui.Text(c, title).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).SingleLine()
			if p != nil && p.Dir != "" {
				ui.Text(c, proto.ShortDir(p.Dir)).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0).Shrink(2)
			}
			if keys := a.scratchKeys(); keys != "" {
				keyHint(c, pal, keys, locales.ScratchHide())
			}
			ui.Spacer(c)
			a.controlsRoom(c, 0)
		})
		ui.Column(c.Key("scratch-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			var e *termEntry
			if p != nil {
				a.ensureTerm(p.ID)
				e = a.terms[p.ID]
			}
			switch {
			case e != nil && e.term != nil:
				ref := a.paneRef(p.ID)
				terminal.View(c.Key("term-"+p.ID), e.term).Fill().Bind(ref)
			case e != nil && e.err != "":
				a.message(c, pal, locales.PaneCantShow(), e.err, "", nil)
			default:
				ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c) })
			}
		})
	})
}

func (a *App) holdScratch() {
	q := &a.quick
	a.holdKeys("scratch", scratchWait, func() bool {
		if !q.drop {
			return true
		}
		p := scratchPane(a.session(q.session))
		if p == nil {
			return false
		}
		a.ensureTerm(p.ID)
		e := a.terms[p.ID]
		return e != nil && (e.term != nil || e.err != "")
	})
}

func (a *App) scratchKeys() string {
	tk := &a.tk
	if !a.keysOn() || tk.reg == nil {
		return ""
	}
	ks := tk.reg.GetKeys("toggle_scratch")
	if len(ks) == 0 {
		return ""
	}
	return chordLabel(tk.leader) + " " + ks[0]
}

func (a *App) quickTermFor(id string) *terminal.Terminal {
	if q := &a.quick; q.pane == id && q.e != nil {
		return q.e.term
	}
	return nil
}

func (a *App) termFor(id string) *terminal.Terminal {
	if e := a.terms[id]; e != nil && e.term != nil {
		return e.term
	}
	return a.quickTermFor(id)
}
