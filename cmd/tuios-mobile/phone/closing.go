package phone

import (
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	closeWait  = 6 * time.Second
	closeLater = time.Second
)

type closingPane struct {
	r    Route
	name string
	undo *undoOffer
	end  func()
	stop func() bool
}

func (a *App) closePane(r Route, name string) {
	if !a.may(r.Machine, "write") {
		return
	}
	a.pending <- func() { a.hidePane(r, name) }
	a.redraw()
}

func (a *App) hidePane(r Route, name string) {
	m := a.machineOf(r.Machine)
	if m != nil && !m.Up() {
		a.toast, a.toastAt = r.Machine+" is offline. The pane did not close.", a.now()
		return
	}
	a.endClosing()
	var once sync.Once
	cl := &closingPane{r: r, name: name}
	cl.end = func() { once.Do(func() { a.endPane(r) }) }
	late := time.AfterFunc(closeWait+closeLater, cl.end)
	cl.stop = func() bool {
		undone := false
		once.Do(func() { undone = true })
		late.Stop()
		return undone
	}
	cl.undo = &undoOffer{text: "Closed " + name + ".", at: a.now(), wait: closeWait, back: func() { a.showAgain(cl) }}
	a.closing = cl
	a.leavePane(r, a.knownPanes(r, m))
	a.gone[r.key()], a.toast, a.undo = true, "", cl.undo
	a.listGen++
}

func (a *App) endPane(r Route) {
	_, err := a.B.Do(r.Machine, "close-window", map[string]any{"session": r.Session, "window": r.Window})
	if err != nil && dc.VerbErrCode(err) != "window_not_found" {
		a.pending <- func() {
			delete(a.gone, r.key())
			a.listGen++
		}
		a.fail(r.Machine, "The pane did not close", err)
	}
	a.B.Refresh()
	a.redraw()
}

func (a *App) endClosing() {
	if cl := a.closing; cl != nil {
		a.closing = nil
		if a.undo == cl.undo {
			a.undo = nil
		}
		go cl.end()
	}
}

func (a *App) showAgain(cl *closingPane) {
	a.closing = nil
	if !cl.stop() {
		a.toast, a.toastAt = "The pane "+cl.name+" is already closed.", a.now()
		return
	}
	delete(a.gone, cl.r.key())
	a.listGen++
	if !a.goTo(cl.r, cl.r.Window, cl.name) {
		a.openPane(cl.r.Machine, cl.r.Session, cl.r.Window, cl.name, cl.r.Harness)
	}
}

func (a *App) stepClosing(c *ui.Context) {
	cl := a.closing
	if cl == nil {
		return
	}
	left := closeWait - a.now().Sub(cl.undo.at)
	if left <= 0 || a.undo != cl.undo {
		a.endClosing()
		return
	}
	c.After(left)
	a.snap.Machines = slices.Clone(a.snap.Machines)
	for i := range a.snap.Machines {
		if m := &a.snap.Machines[i]; m.Name == cl.r.Machine {
			m.State.Agents = slices.DeleteFunc(slices.Clone(m.State.Agents), func(ag dc.Agent) bool {
				return ag.Host == "" && ag.Session == cl.r.Session && ag.Window == cl.r.Window
			})
			m.State.Items = slices.DeleteFunc(slices.Clone(m.State.Items), func(it dc.AttentionItem) bool {
				return it.Session == cl.r.Session && it.Window == cl.r.Window
			})
		}
	}
}

func (a *App) withoutGone(r Route, ws []dc.WindowRow) []dc.WindowRow {
	return slices.DeleteFunc(slices.Clone(ws), func(w dc.WindowRow) bool {
		return a.gone[Route{Machine: r.Machine, Session: r.Session, Window: w.ID}.key()]
	})
}

func (t *Tree) without(pane string) *Tree {
	switch {
	case t == nil:
		return nil
	case t.A == nil && t.B == nil:
		if t.Pane == pane {
			return nil
		}
		return t
	}
	left, right := t.A.without(pane), t.B.without(pane)
	switch {
	case left == nil:
		return right
	case right == nil:
		return left
	case left == t.A && right == t.B:
		return t
	}
	return &Tree{Row: t.Row, Ratio: t.Ratio, A: left, B: right}
}

func (a *App) closeButton(c *ui.Context, s *Style, r Route, name string, width float32) {
	if a.viewOnly(r.Machine) {
		return
	}
	b := ui.ButtonBase(c.Key("close-"+r.Window)).Size(width, 48).Shrink(0).Center().Label("Close " + name).KeepFocus()
	b.Children(func() {
		face := ui.Box(c).Size(32, 32).Radius(16).Center().Children(func() { Icon(c, "x", 16, s.Text2) })
		if b.Pressed() {
			face.Background(s.Fill2)
		}
	})
	if b.Clicked() {
		a.closePane(r, name)
	}
}
