package phone

import (
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	keyboardGone = 250 * time.Millisecond
	// handTime is how long a pane that goes leaves the keyboard for the next.
	handTime = 400 * time.Millisecond
	// comesBack is the longest time that the keyboard needs to show itself for a
	// pane that just got the focus.
	comesBack = time.Second
)

func (a *App) keyboardUp() bool { return ui.Current().SafeArea().Get().Bottom >= keyboardRoom }

// steady is a rule on the room of a page that says where a text box stands. It
// changes only while nobody writes and the keyboard is away, so a box with the
// focus stays the same element. A box that moves in the tree loses the focus, and
// the keyboard closes.
func (a *App) steady(writes, rule func() bool) func() bool {
	now := ui.NewSignal(ui.Untrack(rule))
	ui.Watch(func() [2]bool { return [2]bool{writes() || a.keyboardUp(), rule()} }, func(v, _ [2]bool) {
		if !v[0] {
			now.Set(v[1])
		}
	})
	return now.Get
}

// overKeys scrolls el into sight when the keyboard is up and a text box in el
// has the focus. It waits until the keyboard has its full height, and does it
// again when above changes, the words that come and go over el, the only text box of
// its page.
func overKeys(el ui.Element, above ...func() string) {
	type room struct {
		in   float32
		over string
	}
	c, turn := ui.Current(), 0
	safe := c.SafeArea()
	ui.Watch(func() room {
		now := room{in: safe.Get().Bottom}
		if now.in < keyboardRoom || len(above) == 0 && !el.FocusWithin() {
			return room{}
		}
		for _, words := range above {
			now.over += words()
		}
		return now
	}, func(now, _ room) {
		turn++
		if mine := turn; now.in > 0 {
			c.After(keyboardGone, func() {
				if mine == turn {
					el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
				}
			})
		}
	})
}

func (a *App) watchKeyboard() {
	c := ui.Current()
	stop := func() {
		if v := a.term.typing; v != nil && v.keys.Focused() {
			v.focus()
			return
		}
		c.Blur()
	}
	ui.Watch(a.away.Get, func(away, _ bool) {
		if away {
			stop()
		}
	})
	ui.Watch(a.keyboardUp, func(up, was bool) {
		if up || !was {
			return
		}
		c.After(keyboardGone, func() { a.endTyping(stop) })
	})
}

// endTyping calls stop when the person closed the keyboard. A menu closes it
// too, and gives the focus back while the keyboard still goes. The keyboard then
// has comesBack to show itself.
func (a *App) endTyping(stop func()) {
	c := ui.Current()
	if ui.Untrack(a.keyboardUp) || !c.FocusTakesText() {
		return
	}
	if left := comesBack - a.now().Sub(a.term.taken); a.term.typing != nil && left > 0 {
		c.After(left, func() { a.endTyping(stop) })
		return
	}
	stop()
}

// slide is a page that moves as one when the keyboard comes and goes. The
// system gives the new room at once. The page keeps its height then, and goes
// to the new one while the keyboard moves.
type slide struct {
	on   *ui.Signal[bool]
	tall *ui.Animated
	size ui.Reader[ui.Size]
	page ui.Element
}

func newSlide() *slide {
	return &slide{on: ui.NewSignal(false), tall: ui.NewAnimated(0, boardTime)}
}

// height is how tall a part of the page is in this frame of the move, from its
// height in the last one.
func (l *slide) height(part float32) float32 {
	if !l.on.Get() {
		return part
	}
	return max(0, l.tall.Get()-l.size.Peek().Height+part)
}

// halfFolded says that the device stands like a laptop, with the fold across.
func (a *App) halfFolded() bool {
	a.on()
	return a.snap.Fold.Posture == appui.Tabletop && !a.lay.Get().First.Empty()
}

// underFold is the room to leave free under the panes, so that they end at the
// fold. The keys and the actions are on the part that lies on the table.
func (a *App) underFold(l *slide) float32 {
	if !a.halfFolded() {
		return 0
	}
	return max(0, l.page.LayoutBounds().Y+l.size.Get().Height-a.term.bar.room.Get().keys-a.lay.Get().First.H)
}

func (l *slide) draw(page func()) {
	c, safe := ui.Current(), ui.Current().SafeArea()
	room := ui.Box().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative))
	full := room.Size()
	ends := func() {
		if l.tall.Target() == full.Peek().Height && ui.Untrack(l.tall.Settled) {
			l.on.Set(false)
		}
	}
	ui.Watch(func() float32 { return safe.Get().Bottom }, func(now, was float32) {
		h := full.Peek().Height
		if h == 0 || now == was {
			return
		}
		if !l.on.Peek() {
			l.tall.Jump(h)
			l.on.Set(true)
		}
		c.After(50*time.Millisecond, ends)
	})
	ui.Watch(full.Get, func(now, was ui.Size) {
		switch {
		case !l.on.Peek():
		case now.Width != was.Width:
			l.on.Set(false)
		default:
			l.tall.Animate(now.Height, boardTime)
		}
	})
	ui.Watch(l.tall.Settled, func(done, _ bool) {
		if done {
			ends()
		}
	})
	room.Children(func() {
		el := column(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(func() s.Length {
			if l.on.Get() {
				return s.Px(l.tall.Get())
			}
			return s.Percent(100)
		}))
		l.page, l.size = el, el.Size()
		el.Children(page)
	})
}
