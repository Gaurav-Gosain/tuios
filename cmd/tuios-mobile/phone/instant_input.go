package phone

import (
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type openingPane struct {
	term  *termview.Term
	input []byte
	full  bool
}

func (p *openingPane) Term() *termview.Term { return p.term }
func (p *openingPane) Send(b []byte) {
	if p.full || len(b) > 1<<20-len(p.input) {
		p.full = true
		return
	}
	p.input = append(p.input, b...)
}
func (p *openingPane) Refusal() error {
	if p.full {
		return ErrInputFull
	}
	return nil
}
func (p *openingPane) Err() string        { return "" }
func (p *openingPane) Fit(int, int)       {}
func (p *openingPane) Used()              {}
func (p *openingPane) Unsent() (int, int) { return len(p.input), 0 }
func (p *openingPane) SendUnsent()        {}
func (p *openingPane) DropUnsent()        { p.full = false }
func (p *openingPane) Closed() bool       { return false }
func (p *openingPane) Close()             {}

func (a *App) bindPane(st *stage, local, id string) {
	if st.bound == nil {
		st.bound = map[string]string{}
	}
	st.bound[local] = id
	if st.pane == local {
		st.pane = id
	}
	if st.prev == local {
		st.prev = id
	}
	for space, last := range st.last {
		if last == local {
			st.last[space] = id
		}
	}
	for _, r := range []*Route{a.term.now, a.term.last.Peek()} {
		if r != nil && r.Window == local && r.Machine == st.at.Machine && r.Session == st.at.Session {
			r.Window = id
		}
	}
	from, to := st.route(local), st.route(id)
	if fit, ok := a.term.resize[from.key()]; ok {
		a.term.resize[to.key()] = fit
		delete(a.term.resize, from.key())
	}
	if p := a.openOf(from); p != nil {
		wait := p.Pane.(*openingPane)
		delete(a.term.open, from.key())
		a.term.open[to.key()] = p
		p.route = to
		for _, v := range p.views {
			v.r = to
			v.dressed = false
		}
		p.Pane = a.B.OpenPane(to.Machine, to.Session, id, p.changed)
		if held := wait.term.Latched(); held != 0 {
			t := p.Term()
			if locked := wait.term.Locked(); locked != 0 {
				t.Lock(locked, true)
			}
			if diff := held ^ t.Latched(); diff != 0 {
				t.Latch(diff)
			}
		}
		if len(wait.input) > 0 {
			p.Send(wait.input)
		}
		if p.seen() {
			p.Used()
		}
		p.check()
		p.repaint()
	}
}

func (a *App) keepOpening(st *stage, local string) {
	from := st.route(local)
	if r := a.term.now; r != nil && r.key() == from.key() {
		a.term.now = a.term.last.Peek()
		a.term.last.Set(nil)
	}
	if r := a.term.last.Peek(); r != nil && r.key() == from.key() {
		a.term.last.Set(nil)
	}
	if p := a.openOf(from); p != nil {
		wait := p.Pane.(*openingPane)
		if len(wait.input) > 0 {
			st.saved = append(st.saved, wait.input)
			wait.input = nil
		}
	}
}
