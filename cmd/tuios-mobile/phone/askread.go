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
}

type askPart struct {
	el   ui.Element
	size ui.Size
	to   float32
}

func newAskRead() *askRead { return &askRead{sees: ui.NewSignal(sightNone)} }

// must makes el a part that the person has to see before an answer allows the
// request.
func (w *askRead) must(el ui.Element) {
	w.parts = append(slices.DeleteFunc(w.parts, func(p *askPart) bool { return !p.el.Valid() }), &askPart{el: el})
	w.fits = false
}

func (p *askPart) look(rests bool) (whole bool) {
	box, at := p.el.LayoutBounds(), p.el.Shown()
	if size := (ui.Size{Width: box.W, Height: box.H}); size != p.size {
		p.size, p.to = size, 0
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
		whole = p.look(rests) && whole
		read = p.read() && read
	}
	if !laid {
		return sightNone
	}
	if rests && whole && w.allow.Valid() && w.allow.Shown().H >= w.allow.LayoutBounds().H-1 {
		w.fits = true
	}
	if whole || read && !w.fits {
		return sightWhole
	}
	return sightPart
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
	return r.Item != nil && r.Item.Kind == dc.AttentionApproval && (sees == sightPart || len(q.read.parts) == 0)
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

// allows reports whether the answer id lets the agent do what it asks.
func allows(r Row, id string) bool {
	if r.Item == nil || r.Item.Kind != dc.AttentionApproval {
		return false
	}
	return slices.ContainsFunc([]string{"once", "always", answerApprove, answerChoose}, func(p string) bool { return strings.HasPrefix(id, p) })
}
