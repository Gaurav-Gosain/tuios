package phone

import (
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const readMore = "Read more"

type sight int

const (
	// sightNone is before the first frame of a card. The answers have their
	// names, and take no press.
	sightNone sight = iota
	sightPart
	sightWhole
)

// askRead follows how much of a request is on the screen. Each card of a
// question has one, and press asks it, so no card allows a request that the
// person cannot see: the whole command and each line about the risk.
//
// A request that fits with its button must be on the screen in full. Of a longer
// one, each line must have been there.
type askRead struct {
	parts []*askPart
	allow ui.Element
	sees  *ui.Signal[sight]
	fits  bool
	// saw is set while the person has read all of a request that is longer than
	// its room.
	saw *ui.Signal[bool]
}

type askPart struct {
	el   ui.Element
	size ui.Size
	to   float32
}

func newAskRead() *askRead { return &askRead{sees: ui.NewSignal(sightNone), saw: ui.NewSignal(false)} }

// must makes el a part that the person has to see before an answer allows the
// request.
func (w *askRead) must(el ui.Element) {
	w.parts = append(slices.DeleteFunc(w.parts, func(p *askPart) bool { return !p.el.Valid() }), &askPart{el: el})
	w.fits = false
}

// alike reports whether a and b are the same length. A part that moves can change
// its size by a rounding error.
func alike(a, b float32) bool { return a-b < 0.5 && b-a < 0.5 }

func (p *askPart) look(rests bool) (whole bool) {
	box, at := p.el.LayoutBounds(), p.el.Shown()
	if !alike(box.W, p.size.Width) || !alike(box.H, p.size.Height) {
		p.size, p.to = ui.Size{Width: box.W, Height: box.H}, 0
	}
	if rests && at.H > 0 && at.Y <= p.to+1 {
		p.to = max(p.to, at.Y+at.H)
	}
	return at.H >= box.H-1
}

func (p *askPart) read() bool { return p.to >= p.size.Height-1 }

// look reads the last frame. A card that still finds its size shows no line long
// enough to read, so only the lines of one that rests count as seen.
func (w *askRead) look(rests bool) sight {
	whole, read, laid := true, true, false
	for _, p := range w.parts {
		if !p.el.Valid() || p.el.LayoutBounds().W == 0 {
			continue
		}
		laid = true
		was := p.size
		whole = p.look(rests) && whole
		if p.size != was {
			w.fits = false
		}
		read = p.read() && read
	}
	if !laid {
		return sightNone
	}
	if rests && whole && w.allow.Valid() && w.allow.Shown().H >= w.allow.LayoutBounds().H-1 {
		w.fits = true
	}
	now := sightPart
	if whole || read && !w.fits {
		now = sightWhole
	}
	w.saw.Set(now == sightWhole && (!whole || w.saw.Peek()))
	return now
}

// more scrolls to the first lines that the person did not see.
func (w *askRead) more() {
	for _, p := range w.parts {
		if !p.el.Valid() {
			continue
		}
		at := p.el.Shown()
		switch {
		case !p.read():
			p.el.Reveal(ui.Rect{Y: p.to, W: p.size.Width, H: min(p.size.Height-p.to, max(at.H*0.85, 40))})
			return
		case at.H < p.size.Height-1 && w.fits:
			p.el.Reveal(ui.Rect{W: p.size.Width, H: p.size.Height})
			return
		}
	}
}

// sawAll says that a request was longer than its room, and that all of it was on
// the screen. The person then sees only a part of what the button allows.
func (q *asked) sawAll() {
	ui.Show(func() bool {
		it := q.row().Item
		return q.read.saw.Get() && it != nil && it.Kind == dc.AttentionApproval
	}, func() {
		txt(func() string {
			q.a.on()
			r := q.row()
			_, cmd := Decision(r.Item)
			if v := q.a.askOf(r.Row); v.held != nil && len(v.held.Target) > len(cmd) {
				cmd = v.held.Target
			}
			if n := strings.Count(strings.TrimSpace(cmd), "\n"); n > 0 {
				return itoa(n+1) + " lines. You saw all of them."
			}
			return "You saw all of it."
		}, font.Small, tone.Text2).Role(ui.RoleStatus)
	})
}

// fromTop takes the page to its start when the request changes, so the person
// reads the new one from its first line.
func (q *asked) fromTop(at *ui.ScrollState) {
	ui.Watch(func() string {
		q.a.on()
		v := q.a.askOf(q.row().Row)
		if v.held == nil {
			return v.sig
		}
		return v.sig + "\x00" + v.held.Target
	}, func(now, was string) {
		if was != "" && !strings.HasPrefix(now, was+"\x00") {
			at.ScrollTo(0, 0)
		}
	})
}

// confirms reports whether the next press of the same button allows the request.
func (q *asked) confirms() bool {
	q.a.on()
	return strings.HasPrefix(q.a.risk, q.a.askOf(q.row().Row).mark()+"\x00")
}

// follows keeps what the card shows up to date. The answers take no press in the
// moment that they change their names.
func (q *asked) follows() { ui.AfterFrame(q.glance) }

func (q *asked) glance() {
	was, now := q.read.sees.Peek(), q.read.look(q.armed.Peek())
	if was == now {
		return
	}
	q.read.sees.Set(now)
	if was == sightPart && q.armed.Peek() {
		q.hold()
	}
}

// partly reports that the card shows a part of a request that one of its answers
// allows. A card that names no part to see shows none of it.
func (q *asked) partly(r Row) bool {
	sees := q.read.sees.Get()
	return consents(r.Item) && (sees == sightPart || len(q.read.parts) == 0)
}

// command shows what a request on a card of a list is about. It is whole where
// the card can allow it.
func (q *asked) command(words func() string) {
	spans := func() []ui.Span {
		if text := words(); !runs(q.row().Item) {
			return []ui.Span{{Text: text}}
		} else {
			return commandText(text)
		}
	}
	q.read.must(coded(spans, font.Command).Style(s.MaxLines(func() int {
		if quickly(q.row().Row) {
			return 0
		}
		return cardLines
	})))
}

// consents reports whether an answer to it can let the agent act: a request, or a
// plan. The person sees all of it before such an answer goes.
func consents(it *dc.AttentionItem) bool {
	return it != nil && (it.Kind == dc.AttentionApproval || isPlan(it))
}

// allows reports whether the answer id lets the agent do what it asks.
func allows(r Row, id string) bool {
	if !consents(r.Item) {
		return false
	}
	return slices.ContainsFunc([]string{"once", "always", answerApprove, answerChoose}, func(p string) bool { return strings.HasPrefix(id, p) })
}
