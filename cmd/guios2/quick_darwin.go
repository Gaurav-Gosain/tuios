//go:build darwin

package main

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const (
	quickAction = "quickTerminal.toggle"
	quickHeight = 0.4
	quickSlide  = 180 * time.Millisecond
)

type quickTerm struct {
	win      *mygo.Window
	shown    bool
	keys     string
	back     string
	creating string
	slides   atomic.Int64
}

func (a *app) wireQuickTerminal() {
	a.ch.reg.Handle(a.toggleQuickTerminal, quickAction)
	a.ch.refreshQuick = a.applyQuickShortcut
	a.applyQuickShortcut()
}

func (a *app) applyQuickShortcut() {
	var acc string
	if a.cfg != nil {
		for _, key := range a.cfg.Keybindings.GUI[config.GUIMenuIDs()[quickAction]] {
			if acc = actions.Accelerator(key); acc != "" {
				break
			}
		}
	}
	if acc == a.quick.keys {
		return
	}
	if a.quick.keys != "" {
		mygo.GlobalShortcut.Unregister(a.quick.keys)
		a.quick.keys = ""
	}
	if acc == "" {
		return
	}
	if err := mygo.GlobalShortcut.Register(acc, a.toggleQuickTerminal); err != nil {
		a.notify(locales.ToastGlobalShortcutFailed(acc, err.Error()))
		return
	}
	a.quick.keys = acc
}

func (a *app) toggleQuickTerminal() {
	if a.quick.shown {
		a.hideQuickTerminal()
		return
	}
	a.showQuickTerminal()
}

func (a *app) scratchPaneID() string {
	sid := a.st.Selected.Peek()
	ss := a.st.Session(sid)
	if ss == nil {
		return ""
	}
	d := ss.Data.Peek()
	for _, p := range d.Scratch {
		if p.ID == d.Focus {
			return p.ID
		}
	}
	for _, p := range d.Scratch {
		if p.ScratchName == config.DefaultScratchName {
			return p.ID
		}
	}
	if len(d.Scratch) > 0 {
		return d.Scratch[0].ID
	}
	return ""
}

func (a *app) ensureScratchPane() {
	sid := a.st.Selected.Peek()
	ss := a.st.Session(sid)
	if ss == nil {
		return
	}
	if id := a.scratchPaneID(); id != "" {
		a.st.FocusPane(sid, id)
		return
	}
	if a.quick.creating == sid {
		return
	}
	a.quick.creating = sid
	cl := a.clientForSession(sid)
	d := ss.Data.Peek()
	go func() {
		err := errNoDaemon
		if cl != nil {
			err = cl.Call("scratch", proto.ScratchParams{Session: sid, Dir: d.Pane.Dir, From: d.Focus}, nil)
		}
		a.postUI(func() {
			if a.quick.creating != sid {
				return
			}
			a.quick.creating = ""
			if err != nil && a.st.Selected.Peek() == sid {
				a.hideQuickTerminal()
				a.notify("The quick terminal cannot start. Check the session and try again.")
			}
		})
	}()
}

func (a *app) showQuickTerminal() {
	if a.quick.win == nil {
		a.quick.win = mygo.NewWindow(mygo.WindowOptions{
			Title:         locales.ActionQuickTerminal(),
			Panel:         true,
			Hidden:        true,
			Frameless:     true,
			DisableResize: true,
			Width:         960,
			Height:        400,
			Content:       ui.View(a.quickView),
		})
		a.quick.win.OnClose(func(e *mygo.CloseEvent) {
			e.PreventDefault()
			a.hideQuickTerminal()
		})
		a.quick.win.OnBlur(a.hideQuickTerminal)
	}
	if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
		d := ss.Data.Peek()
		if p := d.FocusPane(); p != nil {
			a.quick.back = p.ID
		}
	}
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	r := mygo.Rectangle{X: wa.X, Y: wa.Y, Width: wa.Width, Height: int(float64(wa.Height) * quickHeight)}
	a.quick.shown = true
	a.slideQuick(r, wa.Y-r.Height, wa.Y, nil)
	a.quick.win.Show()
	a.quick.win.Focus()
	a.ensureScratchPane()
}

func (a *app) hideQuickTerminal() {
	if !a.quick.shown || a.quick.win == nil {
		return
	}
	a.quick.shown = false
	if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
		d := ss.Data.Peek()
		if d.PaneByID(a.quick.back) != nil && (d.Focus == a.scratchPaneID() || ss.Focus.Peek() == a.scratchPaneID()) {
			a.st.FocusPane(d.ID, a.quick.back)
		}
	}
	r := a.quick.win.Bounds()
	a.slideQuick(r, r.Y, r.Y-r.Height, a.quick.win.Hide)
}

func (a *app) slideQuick(r mygo.Rectangle, from, to int, done func()) {
	n := a.quick.slides.Add(1)
	if mygo.Theme.Preferences().ReduceMotion {
		r.Y = to
		a.quick.win.SetBounds(r)
		if done != nil {
			done()
		}
		return
	}
	r.Y = from
	a.quick.win.SetBounds(r)
	start := time.Now()
	go func() {
		tick := time.NewTicker(time.Second / 120)
		defer tick.Stop()
		for range tick.C {
			if a.quick.slides.Load() != n {
				return
			}
			p := min(float64(time.Since(start))/float64(quickSlide), 1)
			ease := 1 - (1-p)*(1-p)*(1-p)
			a.quick.win.SetPosition(r.X, from+int(math.Round(float64(to-from)*ease)))
			if p == 1 {
				if done != nil {
					a.quick.win.Update(func() {
						if a.quick.slides.Load() == n {
							done()
						}
					})
				}
				return
			}
		}
	}()
}

func (a *app) quickView() {
	theme.Apply()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Base)).Children(func() {
		ui.Dynamic(func() {
			sid := a.st.Selected.Get()
			ss := a.st.Session(sid)
			if ss == nil {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(locales.ScratchNoSession()).Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
				return
			}
			_ = ss.Data.Get()
			id := a.scratchPaneID()
			if id == "" {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Spinner()
				})
				return
			}
			a.panes.Pane(id).View()
		})
	})
}
