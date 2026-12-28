package phone

import (
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	// pressDepth is how far the sides of a thing go in under a finger, both
	// together, in points. A small button gets smaller by more of its size
	// than a wide row.
	pressDepth = 9
	pressLeast = 0.9
	pressLight = 0.84
	// pressShows is the least time that a press shows. A quick tap comes with
	// its release in one frame, and must be seen too.
	pressShows = 80 * time.Millisecond
)

// springy makes el answer a finger within one frame: it gets a little smaller
// and lighter, and springs back. It paints only, and only while it moves.
// also gets each press too, for a thing that acts while a finger holds it.
func springy(el ui.Element, also ...func(down bool)) ui.Element {
	c := ui.Current()
	size, light := ui.NewAnimated(1, pressOut), ui.NewAnimated(1, quick)
	var since time.Time
	down := false
	back := func() {
		if !down {
			size.Animate(1, pressOut)
			light.Animate(1, quick)
		}
	}
	return el.Style(ui.LivePose(ui.AnimatedPose{Scale: size}), ui.LiveOpacity(light)).OnPress(func(on bool) {
		for _, fn := range also {
			fn(on)
		}
		if on {
			down, since = true, c.Now()
			if w := el.Bounds().W; w > 0 && !c.Preferences().ReduceMotion {
				size.Animate(max(pressLeast, 1-pressDepth/w), pressIn)
			}
			light.Animate(pressLight, quick)
			return
		}
		down = false
		if left := pressShows - c.Now().Sub(since); left > 0 {
			c.After(left, back)
			return
		}
		back()
	})
}

// act is something a person can do with a thing: in the menu of a long press,
// or behind a row that is swiped.
type act struct {
	icon, name, line string
	danger           bool
	run              func()
}

// lift is a thing that a long press holds up: a copy of it, and its menu.
type lift struct {
	of   ui.Element
	from ui.Rect
	name string
	face func()
	acts []act
}

// onHold gives el the menu of a long press, of the right button of a mouse, and
// of the menu key. The menu shows face, a copy of the thing, over what acts
// returns then. The thing itself is away while its copy shows. A thing with no
// acts has no menu.
func (a *App) onHold(el ui.Element, name string, face func(), acts func() []act) ui.Element {
	return a.onHoldNow(el, fixed(name), face, acts)
}

func (a *App) onHoldNow(el ui.Element, name func() string, face func(), acts func() []act) ui.Element {
	post := ui.Current().Post
	up := func() {
		if list := ui.Untrack(acts); len(list) > 0 {
			a.raised.Set(&lift{of: el, from: el.Bounds(), name: ui.Untrack(name), face: face, acts: list})
		}
	}
	return el.Style(s.Opacity(func() float32 {
		if a.isRaised(el) {
			return 0
		}
		return 1
	})).ContextMenu(func(*ui.Menu) { post(up) })
}

// isRaised says that the menu of el is open, so that el itself is over the page.
func (a *App) isRaised(el ui.Element) bool {
	l := a.raised.Get()
	return l != nil && l.of == el
}

const (
	liftGap  = 10
	liftWide = 420
	menuWide = 270
	liftEdge = 12
)

// liftOver shows the thing that is held up, and its menu below it.
func (a *App) liftOver() {
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	ui.DynamicOn(a.raised.Get, func(l *lift) {
		if l == nil {
			return
		}
		away := func() { a.raised.Set(nil) }
		win, in := ui.Untrack(size.Get), ui.Untrack(safe.Get)
		wide := min(l.from.W, liftWide*max(1, a.scale()), win.Width-2*liftEdge)
		left := max(liftEdge, min(l.from.X, win.Width-wide-liftEdge))
		end := left+min(menuWide*a.scale(), win.Width-2*liftEdge) > win.Width-liftEdge
		ui.Overlay(func() {
			back := column(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Align(s.Start),
				s.Padding(in.Top+8, liftEdge, in.Bottom+8, left), s.Background(tone.Scrim), ui.Animate(overMove), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).
				Modal().OverlayShortcut(0, ui.KeyEscape, away).OnClick(away)
			back.Children(func() {
				ui.Box().Style(s.Basis(max(0, l.from.Y-in.Top-8)), s.Shrink(1000), s.MinHeight(0))
				column(s.Width(wide), s.MaxHeight(s.Percent(40)), s.NoShrink(true), s.Overflow(s.Clip), raisedStyle, s.Radius(appui.CardRadius),
					ui.Animate(overMove), s.Enter(s.Scale(0.96)), s.Exit(s.Opacity(0), s.Scale(0.98))).IgnoreInput(true).AccessHidden(true).Children(l.face)
				ui.Box().Style(s.Height(liftGap), s.NoShrink(true))
				ox, side, room := float32(0), s.Start, win.Width-left-liftEdge
				if end {
					ox, side, room = 1, s.End, win.Width-2*liftEdge
				}
				menu := column(cardStyle, s.Width(min(menuWide*a.scale(), room)), s.AlignSelf(side), s.MinHeight(0), s.Shrink(1), s.Overflow(s.Scroll), s.Origin(ox, 0), grows()).
					Role(ui.RoleMenu).Label("Menu of " + l.name).OnClick(func() {})
				menu.Children(func() {
					for i, x := range l.acts {
						a.actRow(x, i == 0, away)
					}
				})
			})
		})
	})
}

func (a *App) actRow(x act, first bool, away func()) {
	it := item{Icon: x.icon, Name: fixed(x.name), First: first, NoChevron: true, Danger: x.danger, Tap: func() {
		away()
		x.run()
	}}
	if x.line != "" {
		it.Line, it.Path = fixed(x.line), strings.Contains(x.line, "/")
	}
	it.show().Role(ui.RoleMenuItem).Style(s.MinHeight(50), s.NoShrink(true))
}

const (
	swipeTile = 84
	swipeFade = 36
	// swipeAll is the part of a row after which a swipe does the first act.
	swipeAll = 0.55
)

// swipes shows a row that a finger moves to the left, with the two acts that a
// person needs most behind it. A swipe over the whole row does the first one,
// and a tick says so before the finger lifts. key names the row: only one row
// is open at a time. An act that answers a question must never be here.
func (a *App) swipes(key string, first, second act, row func()) ui.Element {
	at, shown := ui.NewSignal(ui.Point{}), ui.NewSignal(ui.Point{})
	held, armed := ui.NewSignal(false), ui.NewSignal(false)
	const open = 2 * swipeTile
	var rest, start ui.Point
	bounds := &ui.Rect{X: -open, W: open}
	box := ui.Box().Style(s.Width(s.Fill), s.Overflow(s.Clip))
	off := ui.NewMemo(func() bool { return held.Get() || shown.Get().X < -0.5 || at.Get().X < 0 })
	close := func() { at.Set(ui.Point{}) }
	ui.Watch(func() bool {
		width := box.Size().Get().Width
		return held.Get() && -shown.Get().X > max(-start.X, width*swipeAll)
	}, func(on, was bool) {
		if on != was && held.Peek() {
			a.feel(FeelStep)
			armed.Set(on)
		}
	})
	ui.Watch(held.Get, func(on, _ bool) {
		if on {
			a.swiped.Set(key)
		}
	})
	ui.Watch(a.swiped.Get, func(now, _ string) {
		if now != key {
			close()
		}
	})
	do := func(x act) func() {
		return func() {
			close()
			x.run()
		}
	}
	box.Children(func() {
		ui.Show(off, func() {
			bg, fg := tone.PrimBg, tone.PrimFg
			if first.danger {
				bg = tone.Err
			}
			ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(s.Percent(100)), s.Width(s.Fill), s.Align(s.Stretch), s.Overflow(s.Clip), s.Radius(16),
				ui.LivePose(func() s.Transform { return s.Transform{X: shown.Get().X} })).Children(func() {
				under := s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Background(bg))
				ui.Box().Style(under, s.Left(swipeTile), s.Right(0))
				ui.Box().Style(under, s.Left(0), s.Width(swipeTile), lit(armed.Get))
				swipeFace(second, tone.Fill2, tone.Text, do(second), shown, swipeTile, held.Get).Style(lit(func() bool { return !armed.Get() }))
				swipeFace(first, bg, fg, do(first), shown, open, held.Get)
			})
		})
		ui.Box().Style(s.Width(s.Fill)).Draggable(at, ui.DraggableOptions{
			Axis: s.Horizontal, Bounds: bounds, Rigid: true, Animation: sheetSpring, Shown: shown, Dragging: held,
			Snap: func(p ui.Point) ui.Point {
				returning := rest.X == 0 && start.X < 0 && shown.Peek().X >= start.X
				if returning || armed.Peek() || p.X > -open/2 {
					return ui.Point{}
				}
				return ui.Point{X: -open}
			},
			OnDragEnd: func(ui.Point) {
				if armed.Peek() {
					armed.Set(false)
					first.run()
				}
			},
		}).OnPointer(func(ev ui.PointerEvent) {
			if ev.Button != 0 {
				return
			}
			w := max(open, box.Size().Peek().Width)
			bounds.X, bounds.W = -w, w
			switch ev.Kind {
			case ui.PointerPress:
				start = shown.Peek()
				if dest := at.Peek(); dest.X == 0 || dest.X == -open {
					rest = dest
				}
			case ui.PointerMove:
				if ev.Pointer == ui.PointerTouch && ev.Window == (ui.Point{}) {
					bounds.X, bounds.W = shown.Peek().X, 0
				}
			case ui.PointerCancel:
				armed.Set(false)
				if start != rest {
					from, to := start, rest
					ui.Current().Post(func() {
						if !held.Peek() && at.Peek() == from {
							at.Set(to)
						}
					})
				}
			}
		}).Children(func() {
			row()
			ui.Show(func() bool { return at.Get().X < 0 && !held.Get() }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).AccessHidden(true).OnClick(close)
			})
		})
		ui.Show(off, func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(swipeFade),
				ui.GradientFill(ui.LinearGradient{From: tone.Ground, To: tone.Ground.Alpha(0), Angle: 90, Start: 0.35, End: 1}),
				ui.LiveOpacity(func() float32 { return min(1, -shown.Get().X/swipeFade) }))
		})
	})
	return box
}

func lit(on func() bool) s.Attr {
	return ui.LiveOpacity(func() float32 {
		if on() {
			return 1
		}
		return 0
	})
}

func swipeFace(x act, bg, fg s.Color, do func(), shown *ui.Signal[ui.Point], edge float32, dragging func() bool) ui.Element {
	reveal := func() float32 { return min(1, max(0, 1+(-shown.Get().X-edge)/8)) }
	hidden := func() bool { return dragging() || reveal() == 0 }
	return ui.ButtonBase().Style(s.Direction(s.Vertical), s.Width(swipeTile), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.Overflow(s.Clip),
		s.Pressed(s.Opacity(pressLight))).Label(x.name).IgnoreInput(hidden).AccessHidden(hidden).OnClick(do).Children(func() {
		column(ui.LiveOpacity(reveal), s.Width(swipeTile), s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(func() {
			Icon(x.icon, 20, fg)
			line(x.name, font.Small, fg)
		})
	})
}

// aim names what the buttons of the page in use act on: the pane, or the
// question. It can change while a finger is down, and the press then does
// nothing. A sheet, a dialog and a part that acts on something else names its
// own with ui.Element.PressKey.
func (a *App) aim(t Tab) string {
	at := ui.Untrack(a.routers[t].Path)
	r, over := a.routeAt(at)
	if !over && t == TabTerminal {
		r = a.lastStage()
		r.Kind = routeSession
	}
	switch r.Kind {
	case routeSession, routePane:
		st := a.stageOf(r)
		return at + "\x00" + a.paneIn(st, a.panes(st))
	case routeItem:
		if x, ok := a.itemRow(r); ok {
			return at + "\x00" + a.askOf(x).mark()
		}
	case routeTalk:
		if x, ok := a.agentRow(r); ok {
			return at + "\x00" + a.askOf(x).mark()
		}
	}
	return at
}

// startAim names what Start acts on.
func (a *App) startAim() string {
	machine, _, n := a.chosen()
	card := ""
	if n.Card != nil {
		card = n.Card.Key()
	}
	return strings.Join([]string{machine, n.Folder, n.Harness, card}, "\x00")
}
