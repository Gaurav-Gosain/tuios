//go:build darwin

package main

import (
	"log"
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
	win    *mygo.Window
	shown  bool
	keys   string
	slides atomic.Int64
}

func (a *app) wireQuickTerminal() {
	a.ch.reg.Handle(a.toggleQuickTerminal, quickAction)
	if a.cfg != nil {
		if ks := a.cfg.Keybindings.GUI[quickAction]; len(ks) > 0 {
			acc := actions.Accelerator(ks[0])
			if acc != "" {
				if err := mygo.GlobalShortcut.Register(acc, a.toggleQuickTerminal); err != nil {
					log.Println("guios2: quick terminal shortcut:", err)
				} else {
					a.quick.keys = acc
				}
			}
		}
	}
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
	cl := a.client()
	if cl == nil {
		return
	}
	d := ss.Data.Peek()
	go func() {
		_ = cl.Call("scratch", proto.ScratchParams{Session: sid, Dir: d.Pane.Dir, From: d.Focus}, nil)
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
	a.ensureScratchPane()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	r := mygo.Rectangle{X: wa.X, Y: wa.Y, Width: wa.Width, Height: int(float64(wa.Height) * quickHeight)}
	a.quick.shown = true
	a.slideQuick(r, wa.Y-r.Height, wa.Y, nil)
	a.quick.win.Show()
	a.quick.win.Focus()
}

func (a *app) hideQuickTerminal() {
	if !a.quick.shown || a.quick.win == nil {
		return
	}
	a.quick.shown = false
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
