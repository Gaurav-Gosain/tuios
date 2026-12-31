package phone

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	minFitCols = 20
	minFitRows = 6
	usedFor    = 10 * time.Second
	keepOpen   = 2 * time.Second

	leastText = 0.5
	mostText  = 2.5
)

type terminals struct {
	open   map[string]*openPane
	scale  *ui.Signal[float32]
	resize map[string]bool
	usedAt time.Time

	typing *paneView
	now    *Route
	last   *ui.Signal[*Route]
	handed time.Time
	taken  time.Time

	strips *ui.Signal[trayLift]

	stage func(id string) bool
	page  func(Route) menuPage
	bar   keyBar
}

func newTerminals() *terminals {
	return &terminals{last: ui.NewSignal[*Route](nil), open: map[string]*openPane{}, scale: ui.NewSignal(float32(1)), resize: map[string]bool{}, strips: ui.NewSignal(trayLift{}), bar: newKeyBar()}
}

type inputOwner interface {
	InputState() (pending, saved bool, notice string)
	DismissInputLimit(discardCopy bool)
	ParkInput(bool)
	SetInputHidden(bool)
	RetryBlocked() bool
}

type openPane struct {
	stopDrop func()
	dropDue  bool
	starting bool

	Pane
	a     *App
	route Route
	views []*paneView
	due   atomic.Bool
	state *ui.Signal[paneHealth]
}

type paneHealth struct {
	err, refusal  string
	closed        bool
	opening       bool
	saved         bool
	noRetry       bool
	notice        string
	waiting, late int
	held, locked  termview.Mods
}

func (a *App) pane(r Route) *openPane {
	k := r.key()
	if p := a.term.open[k]; p != nil {
		return p
	}
	p := &openPane{a: a, route: r}
	if provisional(r.Window) {
		p.starting = true
		p.Pane = &openingPane{term: termview.New(80, 24, termview.Palette{}, nil)}
	} else {
		p.Pane = a.B.OpenPane(r.Machine, r.Session, r.Window, p.changed)
	}
	p.state = ui.NewSignal(p.health())
	a.term.open[k] = p
	if post := a.post.Load(); post != nil {
		(*post)(func() { a.change(func() {}) })
	}
	return p
}

func (p *openPane) changed() {
	post := p.a.post.Load()
	if post == nil || p.due.Swap(true) {
		return
	}
	(*post)(p.tell)
}

func (p *openPane) tell() {
	p.due.Store(false)
	if p.a.term.open[p.route.key()] != p {
		return
	}
	p.repaint()
	p.check()
}

func (p *openPane) repaint() {
	for _, v := range p.views {
		v.box.Repaint()
	}
}

func (p *openPane) health() paneHealth {
	h := paneHealth{err: p.Err(), closed: p.Closed()}
	if p.starting {
		if !provisional(p.route.Window) {
			f := p.Term().Frame()
			p.starting = frameText(f, 0, 0) == "" && len(f.Images) == 0 && !h.closed
		}
		h.opening = p.starting && h.err == ""
	}
	if err := p.Refusal(); err != nil {
		h.refusal = err.Error()
	}
	h.waiting, h.late = p.Unsent()
	if owner, ok := p.Pane.(inputOwner); ok {
		_, h.saved, h.notice = owner.InputState()
		h.noRetry = owner.RetryBlocked()
	}
	h.held, h.locked = p.Term().Latched(), p.Term().Locked()
	return h
}

func (p *openPane) check() {
	was, now := p.state.Peek(), p.health()
	if was != now {
		p.state.Set(now)
		if was.closed != now.closed || was.err != now.err {
			p.a.change(func() {})
		}
	}
	if p.dropDue {
		p.drop()
	}
}

func (p *openPane) seen() bool {
	return slices.ContainsFunc(p.views, func(v *paneView) bool { return v.on })
}

func (p *openPane) show(v *paneView) {
	if p.stopDrop != nil {
		p.stopDrop()
		p.stopDrop = nil
	}
	p.dropDue = false
	if owner, ok := p.Pane.(inputOwner); ok {
		owner.SetInputHidden(false)
		owner.ParkInput(false)
	}
	p.views = append(p.views, v)
}

func (p *openPane) hide(v *paneView) {
	p.views = slices.DeleteFunc(p.views, func(o *paneView) bool { return o == v })
	if len(p.views) > 0 {
		return
	}
	if owner, ok := p.Pane.(inputOwner); ok {
		owner.SetInputHidden(true)
	}
	p.Fit(0, 0)
	p.Term().Trim()
	p.stopDrop = p.a.after(keepOpen, func() {
		p.stopDrop = nil
		p.dropDue = true
		p.drop()
	})
}

func (p *openPane) drop() {
	k := p.route.key()
	if len(p.views) > 0 || p.a.term.open[k] != p {
		return
	}
	if owner, ok := p.Pane.(inputOwner); ok {
		if pending, _, _ := owner.InputState(); pending {
			if p.stopDrop == nil {
				p.stopDrop = p.a.after(10*time.Second, func() {
					if p.dropDue && p.a.term.open[k] == p {
						owner.ParkInput(true)
					}
				})
			}
			return
		}
	} else if waiting, late := p.Unsent(); waiting+late > 0 {
		return
	}
	if p.stopDrop != nil {
		p.stopDrop()
		p.stopDrop = nil
	}
	delete(p.a.term.open, k)
	delete(p.a.term.resize, k)
	p.Close()
}

func (a *App) openOf(r Route) *openPane { return a.term.open[r.key()] }

func (a *App) fits(key string) bool {
	if on, ok := a.term.resize[key]; ok {
		return on
	}
	return a.Settings().FitPanes
}

func (a *App) used() { a.term.usedAt = a.now() }

func (a *App) seeInput(ev ui.InputEvent) {
	if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText {
		a.awake.acted = a.now()
		if !a.awake.on {
			a.stayAwake()
		}
	}
	if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown {
		a.used()
		for _, p := range a.term.open {
			if slices.ContainsFunc(p.views, func(v *paneView) bool { return v.on }) {
				p.Used()
			}
		}
	}
}

func (a *App) inUse() bool {
	return !a.term.usedAt.IsZero() && a.now().Sub(a.term.usedAt) < usedFor
}

func (a *App) stripsOver(r Route) float32 {
	if l := a.term.strips.Get(); l.key == r.key() {
		return l.h
	}
	return 0
}

func (a *App) lifted(r Route) float32 {
	h := float32(0)
	for _, l := range []trayLift{a.term.bar.lift.Get(), a.askLift.Get()} {
		if l.key == r.key() {
			h = max(h, l.h)
		}
	}
	return h
}

func (a *App) covered(r Route) float32 {
	if l := a.askCover.Get(); l.key == r.key() {
		return l.h
	}
	return 0
}

func fitTo(p Pane, ps *paneState) {
	switch {
	case ps.fitCols <= 0 || ps.fitRows <= 0:
	case ps.fitCols < minFitCols:
		p.Fit(0, 0)
	default:
		p.Fit(ps.fitCols, max(ps.fitRows, minFitRows))
	}
}

func (a *App) paneAlone() bool {
	a.on()
	top, over := a.top()
	return over && (top.Kind == routePane || top.Kind == routeSession) && a.lay.Get().Short
}

func (a *App) setScale(v float32) {
	v = min(max(v, leastText), mostText)
	if abs(v-1) < 0.01 {
		v = 1
	}
	a.term.scale.Set(v)
}

func (a *App) saveScale() {
	scale := a.term.scale.Peek()
	if scale != a.Settings().TerminalScale {
		a.setSettings(func(s *Settings) { s.TerminalScale = scale })
	}
}

func (a *App) agentOf(machine, session, window string) (*dc.Agent, *dc.AttentionItem) {
	m := a.machineOf(machine)
	if m == nil {
		return nil, nil
	}
	var ag *dc.Agent
	for i := range m.State.Agents {
		if x := m.State.Agents[i]; x.Session == session && x.Window == window {
			ag = &x
		}
	}
	for i := range m.State.Items {
		it := m.State.Items[i]
		if it.Session == session && it.Window == window && appui.NeedsItem(&it) {
			return ag, &it
		}
	}
	return ag, nil
}

func (a *App) remember(r Route) {
	if t := a.term; t.now == nil || t.now.key() != r.key() {
		t.last.Set(t.now)
		t.now = &r
	}
}
