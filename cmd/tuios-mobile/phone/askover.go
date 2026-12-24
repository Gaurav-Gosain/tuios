package phone

import (
	"reflect"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	overRoom = 480
	askRest  = 300
)

type overAsk struct {
	machine, id string
	full        bool
}

func (a *App) askOver(at func() Route, low func() float32) func() bool {
	floats := low != nil
	keys := a.keyboardUp
	typing := func() bool {
		a.on()
		return !a.replying.Get() && (keys() || a.writing.Get() || floats && a.snap.Keyboard && a.term.typing != nil)
	}
	ui.Watch(keys, func(up, _ bool) {
		if !up {
			a.replying.Set(false)
		}
	})
	ui.OnCleanup(func() { a.replying.Set(false) })
	size := ui.Current().Size()
	tight := func() bool { return size.Get().Height < overRoom*a.scale() }
	queue := &AskQueue{}
	here := func() AgentKey {
		r := at()
		return AgentKey{r.Machine, r.Session, r.Window}
	}
	tab := a.tab.Peek()
	now := ui.NewMemoFunc(func() askNow {
		a.on()
		if a.tab.Get() != tab {
			return askNow{}
		}
		ask, ok := queue.Next(questions(a.inbox.Get()), AskPlace{Here: here(), Typing: typing()})
		ask.Full = ask.Full && !tight()
		return askNow{ask, ok}
	}, func(x, y askNow) bool { return reflect.DeepEqual(x, y) })
	ui.Watch(a.away.Get, func(away, was bool) {
		if was && !away {
			a.change(queue.Visit)
		}
	})
	ui.DynamicOn(func() overAsk {
		n := now.Get()
		if !n.ok {
			return overAsk{}
		}
		return overAsk{n.Row.Machine, n.Row.Item.ID, n.Full}
	}, func(k overAsk) {
		if k.id == "" {
			return
		}
		last := ui.Untrack(now.Get).Row
		q := a.asked(func() rowNow {
			if n := now.Get(); n.ok && n.Row.Machine == k.machine && n.Row.Item.ID == k.id {
				last = n.Row
				return rowNow{last, true}
			}
			return rowNow{last, false}
		})
		mine := askHere(last, AskPlace{Here: ui.Untrack(here)})
		q.queue, q.worker = queue, mine && ui.Untrack(at).N == fromLead
		q.here = mine && floats
		more := func() int { return now.Get().More }
		place := func(show func()) {
			row(s.Justify(s.Center), s.NoShrink(true), s.PaddingX(12)).PassThrough(true).Children(func() {
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth)).PassThrough(true).Children(show)
			})
		}
		if floats {
			in := place
			edge := s.Bottom(0)
			if !k.full {
				edge = s.Top(func() s.Length { return s.Px(low()) })
			}
			place = func(show func()) {
				column(s.Position(s.Absolute), s.Left(0), s.Right(0), edge).PassThrough(true).Children(func() { in(show) })
			}
		}
		if !k.full {
			place(func() { a.askLine(q, more, tight, floats) })
			return
		}
		q.reads()
		place(func() { a.askFull(q, more, low) })
	})
	return func() bool {
		n := now.Get()
		return n.ok && n.Full && askHere(n.Row, AskPlace{Here: here()})
	}
}

type askNow struct {
	Ask
	ok bool
}

func (a *App) askLine(q *asked, more func() int, tight func() bool, small bool) {
	grow, side := s.Of(s.Grow(1), s.Basis(0)), s.AlignSelf(s.Stretch)
	if small {
		grow, side = s.Shrink(1), s.AlignSelf(s.Center)
	}
	words := func() string {
		r := q.row()
		w := r.Name() + " " + kindWords(r.Item)
		if n := more(); n > 0 {
			w += ". " + strconv.Itoa(n) + " more"
		}
		return w
	}
	el := tap(words, func() {
		r := ui.Untrack(q.row).Row
		if ui.Untrack(tight) {
			to := itemRoute(r)
			if q.worker {
				to.N = fromLead
			}
			a.Open(to, a.isWide())
			return
		}
		a.change(func() { q.queue.Open(r) })
	}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(10, 12, 10, 16), s.Margin(6, 0), side, s.MinHeight(touch), s.Radius(22), raisedStyle).Children(func() {
		needDot()
		line(words, font.Line, tone.Text).Style(grow)
		Icon("chevron-up", 18, tone.Text3)
	})
	a.lightsAsk(el, q)
}

func needDot() {
	ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
}

func (a *App) lightsAsk(el ui.Element, q *asked) {
	r := ui.Untrack(q.row)
	a.lights(el, seenKey(r.Machine, r.Item.ID))
}

func (a *App) askFull(q *asked, more func() int, low func() float32) {
	size := ui.Current().Size()
	why := ui.NewSignal(false)
	q.small = true
	el := column(cardStyle, s.NoShrink(true), s.Margin(6, 0))
	el.Children(func() {
		row(s.Gap(10), s.Padding(14, 8, 0, 18), s.MinHeight(touch)).Children(func() {
			needDot()
			large := func() bool { return a.scale() >= largeText }
			row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(func() float32 {
				if large() {
					return 0
				}
				return 10
			}), s.Direction(func() s.Axis {
				if large() {
					return s.Vertical
				}
				return s.Horizontal
			}), s.Align(func() s.Alignment {
				if large() {
					return s.Start
				}
				return s.Center
			})).Children(func() {
				line(func() string { return q.row().Name() }, font.Name, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
				line(func() string {
					if n := more(); n > 0 {
						return strconv.Itoa(n) + " more"
					}
					return placeOf(q.row().Row)
				}, font.Line, tone.Text3).Style(s.Shrink(1), s.MinWidth(0))
			})
			button("Later", lookQuiet, func() {
				r := ui.Untrack(q.row).Row
				a.change(func() { q.queue.Later(r) })
			}).Label("Later: "+ui.Untrack(q.row).Name()).Style(s.Padding(10, 14), s.MinHeight(touch))
		})
		ui.ScrollView().Style(s.Shrink(1), columnStyle, s.MaxHeight(func() s.Length {
			h := size.Get().Height
			most := h * 0.38
			if low != nil {
				most = min(most, h-low()-askRest*a.scale())
			}
			return s.Px(max(120, most))
		})).Children(func() {
			column(s.Padding(2, 18, 14, 18), s.Gap(12)).Children(func() {
				txt(q.title, font.Sheet, tone.Text).Role(ui.RoleHeading)
				q.detail()
			})
		})
		var in ui.Element
		in = column(s.Padding(0, 18, 16, 18), s.Gap(10), s.NoShrink(true))
		in.Children(func() {
			q.says()
			q.show(func() float32 { return in.Size().Get().Width - 36 })
			a.askWords(q, why)
		})
	})
	a.footed(el)
	a.lightsAsk(el, q)
}

func (a *App) askWords(q *asked, open *ui.Signal[bool]) {
	ui.DynamicOn(func() replyKind {
		k := q.replyKind()
		if k != replyReason && k != replyAnswer {
			return replyNone
		}
		return k
	}, func(k replyKind) {
		if k == replyNone {
			return
		}
		ui.Show(func() bool { return k == replyAnswer || open.Get() }, func() { q.reply(func() {}) }, func() {
			label := "Reject and say why"
			if r := ui.Untrack(q.row); r.Item.Kind == dc.AttentionPlan {
				label = "Keep planning and say why"
			}
			button(label, lookQuiet, func() { open.Set(true) }).Style(s.MinHeight(touch), s.Padding(8, 16))
		})
	})
}

func (a *App) underAsk() {
	safe := ui.Current().SafeArea()
	ui.Box().Style(s.NoShrink(true), s.Height(func() s.Length {
		if safe.Get().Bottom > 0 {
			return s.Px(0)
		}
		return s.Px(6)
	}))
}
