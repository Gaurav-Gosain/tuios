package phone

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	swipeMark = 140
	swipeHold = 200 * time.Millisecond
	swipeRead = 100 * time.Millisecond
)

type rowSwipe struct {
	key           string
	sig           string
	at            float32
	past, ready   time.Time
	touch, lifted bool
	armed         bool
	finger        uint64
	frame         uint64
}

func (a *App) swipeRow(c *ui.Context, el ui.Element, r Row) {
	key, sig, now := r.Key(), askSig(r), c.Now()
	w := &a.swipe
	if w.key == key && w.frame+1 < a.frame {
		*w = rowSwipe{}
	}
	if el.Pressed() && w.key != key {
		*w = rowSwipe{key: key, sig: sig}
	}
	w.frame = a.frame
	for _, t := range el.Touches() {
		if !w.touch {
			w.touch, w.finger = true, t.ID
		}
		if t.ID == w.finger {
			w.lifted = t.Phase == ui.TouchEnded
		}
	}
	var at ui.Point
	if w.key == key {
		at.X = w.at
	}
	var thrown float32
	el.Draggable(&at, ui.DraggableOptions{Axis: ui.Horizontal, Snap: func(to ui.Point) ui.Point {
		thrown = to.X
		return ui.Point{}
	}})
	if w.key != key {
		return
	}
	if !el.Pressed() {
		done := *w
		*w = rowSwipe{}
		if done.sig != sig || done.lifted != done.touch || el.PressCanceled() {
			return
		}
		if !done.ready.IsZero() && now.Sub(done.ready) >= swipeRead {
			a.swiped(r, done.at)
		} else if !done.armed && abs(thrown) >= swipeMark/2 && thrown*done.at >= 0 {
			a.swipeHint(thrown, !done.past.IsZero())
		}
		return
	}
	if !el.Dragging() {
		return
	}
	if w.sig != sig {
		w.at, w.past, w.ready = at.X, time.Time{}, time.Time{}
		return
	}
	if (at.X > 0) != (w.at > 0) || abs(at.X) < swipeMark {
		w.past, w.ready = time.Time{}, time.Time{}
	}
	w.at = at.X
	if abs(w.at) < swipeMark {
		return
	}
	if w.past.IsZero() {
		w.past = now
	}
	if left := swipeHold - now.Sub(w.past); left > 0 {
		c.After(left)
		return
	}
	if w.ready.IsZero() {
		w.ready, w.armed = now, true
		c.Invalidate()
	}
}

func (a *App) swiped(r Row, at float32) {
	switch a.gesture(swipeSide(at)) {
	case actionInboxAllow:
		a.allow(r)
	case actionInboxDismiss:
		a.deny(r)
	}
}

func (a *App) swipeHint(at float32, far bool) {
	do := ""
	switch a.gesture(swipeSide(at)) {
	case actionInboxAllow:
		do = "allow"
	case actionInboxDismiss:
		do = "reject"
	default:
		return
	}
	if far {
		a.Toast("To " + do + ", hold a moment before you let go.")
	} else {
		a.Toast("To " + do + ", pull further and hold.")
	}
}

func swipeSide(at float32) string {
	if at > 0 {
		return GestureSwipeRight
	}
	return GestureSwipeLeft
}

func (a *App) swipeUnder(c *ui.Context, s *Style, r Row) {
	w := &a.swipe
	if w.key != r.Key() || w.at == 0 || w.sig != askSig(r) {
		return
	}
	label, held := "Allow once", "Release to allow once"
	bg, fg := s.PrimBg, s.PrimFg
	if a.gesture(swipeSide(w.at)) == actionInboxDismiss {
		label, held = "Reject", "Release to reject"
		bg, fg = s.Err, s.Ground
	}
	if w.ready.IsZero() {
		bg, fg = s.Fill, s.Text2
	} else {
		label = held
	}
	under := ui.Row(c.Key("under")).Absolute().Left(-rowInset).Right(-rowInset).Top(0).Bottom(0).Padding(0, 16).AlignItems(ui.Center).
		Radius(appui.PhoneSelRadius).Background(bg)
	if w.at < 0 {
		under.Justify(ui.End)
	}
	under.Children(func() {
		words := s.Txt(c, label, fontNav, fg).Wrap().Width(swipeMark - 28)
		if w.at < 0 {
			words.TextAlign(ui.End)
		}
	})
}

func canSwipe(r Row) bool {
	return r.Item != nil && appui.Answerable(r.Item) && !reviewFirst(r.Item)
}
