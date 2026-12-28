package phone

import (
	"reflect"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	overRoom = 480
	askRest  = 45
	askGrows = 235
	askText  = 56
	askLeast = 64
	// askWhole is more height than a question has: its text does not scroll by
	// itself, and the text and the answers scroll as one.
	askWhole  = 1 << 20
	askEdges  = 24
	paneLeast = 340
	// tileLess is how much smaller than the stage a pane is before it is a tile.
	tileLess = 60
	veilHigh = 28
)

// noBreak is a space at which a line does not break.
const noBreak = "\xc2\xa0"

type overAsk struct {
	machine, id string
	full        bool
}

type askStage struct {
	low func() float32
	at  func(AgentKey) (askSpot, bool)
	// bare says that no pane shows because the machine does not answer.
	bare func() bool
	// waits says that the panes are still on their way. A question waits for its
	// pane then, so it does not show as a line first and as a card a moment later.
	waits func() bool
}

type askSpot struct {
	arrange.Rect
	under, whole float32
}

// askOver shows the first question over the terminals of on, or under a
// conversation that leaves the height of page for it.
func (a *App) askOver(at func() Route, page func() float32, on *askStage) (full, shows func() bool) {
	floats := on != nil
	keys := a.keyboardUp
	typing := func() bool {
		a.on()
		return !a.replying.Get() && (keys() || a.writing.Get() || floats && (a.snap.Keyboard && a.term.typing != nil || a.term.bar.tray.Get() != trayShut))
	}
	ui.Watch(keys, func(up, _ bool) {
		if !up {
			a.replying.Set(false)
		}
	})
	ui.OnCleanup(func() { a.replying.Set(false) })
	size, wide := ui.Current().Size(), ui.NewSignal(ui.Size{})
	tight := func() bool {
		if floats {
			p, _ := on.at(AgentKey{})
			return p.whole-on.low() < a.askNeeds()
		}
		return size.Get().Height < overRoom*a.scale()
	}
	var shown func(AgentKey) bool
	if floats {
		shown = func(k AgentKey) bool { _, ok := on.at(k); return ok }
	}
	queue := &AskQueue{}
	here := func() AgentKey {
		r := at()
		return AgentKey{r.Machine, r.Session, r.Window}
	}
	tab := a.tab.Peek()
	now := ui.NewMemoFunc(func() askNow {
		a.on()
		if a.tab.Get() != tab || floats && on.waits() {
			return askNow{}
		}
		ask, ok := queue.Next(questions(a.inbox.Get()), AskPlace{Here: here(), Shown: shown, Typing: typing()})
		ask.Full = ask.Full && (a.replying.Get() || !tight())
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
		key := agentKey(last)
		q.near, q.pane = mine, floats
		q.sizes = &askSizes{}
		large := ui.NewSignal(false)
		q.here = floats && ui.Untrack(func() bool { return askShown(last, AskPlace{Here: here(), Shown: shown}) })
		spot := func() askSpot {
			p, ok := on.at(key)
			if ok && !large.Get() && (key == here() || p.W >= paneLeast*a.scale()) && p.Y+p.H >= a.askNeeds() {
				return p
			}
			return askSpot{whole: p.whole}
		}
		// chosen is the pane that the person looks at.
		chosen := func() askSpot {
			if p, ok := on.at(here()); ok {
				return p
			}
			return askSpot{}
		}
		own := func() bool { return spot().W > 0 }
		small := func(p askSpot) bool {
			return p.W > 0 && (p.whole-p.H > tileLess || wide.Get().Width-p.W > tileLess)
		}
		room := func() float32 {
			p, top := spot(), on.low()
			if p.W == 0 {
				if h, _ := on.at(here()); small(h) {
					return p.whole - appui.StageGap
				}
				return p.whole - top
			}
			if key != here() {
				if top = p.Y + titleHeight; p.H-titleHeight < a.askNeeds() {
					top = 0
				}
			}
			return p.Y + p.H - top
		}
		more := func() int { return now.Get().More }
		place := func(show func()) {
			row(s.Justify(s.Center), s.NoShrink(true), s.PaddingX(12)).PassThrough(true).Children(func() {
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth)).PassThrough(true).Children(show)
			})
		}
		if floats {
			in := place
			within := func(p func() askSpot) s.Attr {
				return s.Of(s.Left(0), s.Right(0), s.PaddingLeft(func() float32 { return p().X }), s.PaddingRight(func() float32 {
					if p := p(); p.W > 0 {
						return max(0, wide.Get().Width-p.X-p.W)
					}
					return 0
				}))
			}
			at := s.Of(within(chosen), s.Top(func() s.Length {
				if on.bare() {
					return s.Auto
				}
				return s.Px(on.low())
			}), s.Bottom(func() s.Length {
				if on.bare() {
					return s.Px(0)
				}
				return s.Auto
			}))
			if k.full {
				at = s.Of(within(spot), s.Bottom(func() s.Length { return s.Px(spot().under) }))
			}
			place = func(show func()) {
				el := column(s.Position(s.Absolute), at).PassThrough(true)
				ui.Watch(el.Size().Get, func(v, _ ui.Size) {
					if v.Width > 0 {
						wide.Set(v)
					}
				})
				el.Children(func() { in(show) })
			}
		}
		if !k.full {
			if !floats {
				place(func() { a.askLine(q, more, tight, floats, size.Get) })
				return
			}
			across := ui.NewMemo(func() ui.Size {
				if p := chosen(); p.W > 0 {
					return ui.Size{Width: p.W, Height: p.H}
				}
				return size.Get()
			})
			ui.Show(func() bool {
				p := chosen()
				return p.H == 0 || p.Y+p.H-on.low() > touch+12+lineLeast*max(1, a.scale())
			}, func() {
				place(func() {
					high := a.askLine(q, more, tight, floats, across.Get).Size()
					ui.Watch(func() trayLift { return trayLift{at().key(), high.Get().Height + 12} }, func(l, _ trayLift) { a.askCover.Set(l) })
					ui.OnCleanup(func() { a.askCover.Set(trayLift{}) })
				})
			})
			return
		}
		q.reads()
		if !floats {
			place(func() { a.askFull(q, more, page) })
			return
		}
		q.tileFits(room, func() bool { return small(spot()) }, large)
		var card ui.Reader[ui.Size]
		line := ui.NewSignal(ui.Size{})
		place(func() { card = a.askFull(q, more, room).Size() })
		ui.Show(func() bool { return q.sizes.form.Get() == tileLine }, func() {
			place(func() {
				at := a.askTile(q, func() { large.Set(true) }).Size()
				ui.Watch(at.Get, func(v, _ ui.Size) { line.Set(v) })
			})
		})
		ui.Watch(func() trayLift {
			if !own() {
				return trayLift{}
			}
			high := card.Get().Height
			switch q.sizes.form.Get() {
			case tileUnknown:
				return trayLift{}
			case tileLine:
				high = line.Get().Height
			}
			return trayLift{pageOf(routePane, last).key(), high + 12}
		}, func(l, _ trayLift) { a.askLift.Set(l) })
		ui.OnCleanup(func() { a.askLift.Set(trayLift{}) })
	})
	full = func() bool {
		n := now.Get()
		return n.ok && n.Full && askHere(n.Row, AskPlace{Here: here()})
	}
	return full, func() bool { return now.Get().ok }
}

func (a *App) askNeeds() float32 { return askRest + askGrows*a.scale() }

type askNow struct {
	Ask
	ok bool
}

func (a *App) askLine(q *asked, more func() int, tight func() bool, small bool, win func() ui.Size) ui.Element {
	grow, side := s.Of(s.Grow(1), s.Basis(0)), s.AlignSelf(s.Stretch)
	if small {
		grow, side = s.Shrink(1), s.AlignSelf(s.Center)
	}
	words := func() string {
		r := q.row()
		w := r.Name() + " " + kindWords(r.Item)
		if n := more(); n > 0 {
			w += ". " + strconv.Itoa(n) + noBreak + "more"
		}
		return w
	}
	brief := func() string {
		r := q.row()
		w, full := win().Width/a.scale(), float32(lineRoom)
		if more() > 0 {
			full += countRoom
		}
		switch {
		case w < lineRoom*0.7:
			return "Answer " + r.Name()
		case w < full:
			return r.Name() + " needs you"
		}
		return r.Name() + " " + kindWords(r.Item)
	}
	count := func() string {
		if n := more(); n > 0 && win().Width/a.scale() < lineRoom*0.7 {
			return "+" + strconv.Itoa(n)
		}
		if n := more(); n > 0 {
			return strconv.Itoa(n) + noBreak + "more"
		}
		return ""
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
	}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(10, 12, 10, 16), s.Margin(6, 0), side, s.MinHeight(touch), s.MaxWidth(s.Percent(100)), s.Radius(22), raisedStyle, rises()).Children(func() {
		needDot()
		line(brief, font.Line, tone.Text).Style(grow, s.MinWidth(0))
		ui.Show(func() bool { return count() != "" }, func() { line(count, font.Line, tone.Text3).Style(s.NoShrink(true)) })
		Icon("chevron-up", 18, tone.Text3)
	})
	a.lightsAsk(el, q)
	return withMark(el, MarkPill)
}

// cardRoom is the width of a card that has room to say how many questions follow.
const cardRoom = 350

// lineLeast is the part of a pane that stays under the line of a question: its
// last line. A pane with less room shows no question.
const lineLeast = 2*termPad + termSize*termLine

// lineRoom is the width that a window needs for a question line that says what
// the agent asks.
const lineRoom = 380

// countRoom is the room for how many questions follow.
const countRoom = 56

func needDot() {
	ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
}

func (a *App) lightsAsk(el ui.Element, q *asked) {
	r := ui.Untrack(q.row)
	a.lights(el, seenKey(r.Machine, r.Item.ID))
}

// askFull is the card of a question. While the person writes why not, the other
// answers are away: the room is for the risk, the command and the reason.
func (a *App) askFull(q *asked, more func() int, room func() float32) ui.Element {
	size := ui.Current().Size()
	asks := ui.Untrack(q.row).Row
	why := ui.NewSignal(a.saysWhy == askID(asks))
	var head, in ui.Element
	below := ui.NewSignal(float32(0))
	// bare says that the keyboard leaves room for the box of the answer alone.
	bare := func() bool { return false }
	answers := func() {
		in = column(s.Padding(func() s.Edges {
			if bare() {
				return s.Edges{Right: 18, Left: 18}
			}
			return s.Edges{Right: 18, Bottom: 16, Left: 18}
		}), s.Gap(10), s.NoShrink(true))
		foot := in.Size()
		ui.Watch(func() float32 { return foot.Get().Height }, func(h, _ float32) { below.Set(h) })
		in.Children(func() {
			q.risks()
			q.sawAll()
			q.says()
			writes := ui.NewMemo(func() bool { return why.Get() && a.keyboardUp() })
			ui.Show(func() bool { return !writes.Get() }, func() { q.show(func() float32 { return in.Size().Get().Width - 36 }) })
			a.askWords(q, why, func() { a.saysWhy = askID(asks) })
		})
	}
	q.small = true
	el := column(cardStyle, s.NoShrink(true), s.Margin(6, 0), rises())
	sized := q.sizes
	if sized == nil {
		sized = &askSizes{}
	}
	if q.pane {
		el.Style(s.Invisible(func() bool { return q.sizes.form.Get() != tileCard }))
	}
	el.Children(func() {
		head = row(s.Align(s.Start), s.Gap(10), s.Padding(14, 8, 0, 18), s.NoShrink(true))
		above, tall := head.Size(), ui.NewSignal(float32(touch))
		tallOf(head, tall)
		writes := textSize(font.Body)
		bare = func() bool {
			return q.writes.Get() && a.keyboardUp() && room()-tall.Get()-askEdges < max(askText, writes()*font.Body.Line/font.Body.Size+32)
		}
		head.Hidden(bare)
		headTall := func() float32 {
			if bare() {
				return 0
			}
			return tall.Get()
		}
		left := func() float32 { return room() - headTall() - askEdges }
		approval := func() bool { it := q.row().Item; return it != nil && it.Kind == dc.AttentionApproval }
		title, mono := ui.NewSignal(float32(0)), textSize(font.Command)
		least := func() float32 {
			if _, cmd := Decision(q.row().Item); cmd == "" {
				return askLeast * a.scale()
			}
			return title.Get() + askLeast + leastLines*mono()*font.Command.Line/font.Command.Size
		}
		flows := func() bool {
			return (q.all.Get() || approval()) && left()-below.Get() < least()
		}
		sized.head, sized.answers = headTall, below.Get
		head.Children(func() {
			row(s.MinHeight(a.nameRoom), s.NoShrink(true)).Children(needDot)
			a.askWho(q, more, func() bool { return above.Get().Width < cardRoom*a.scale() })
			button("Later", lookQuiet, func() {
				r := ui.Untrack(q.row).Row
				a.change(func() { q.queue.Later(r) })
			}).Label("Later: "+ui.Untrack(q.row).Name()).Style(s.Padding(10, 14), s.MinHeight(touch))
		})
		text := func() {
			veiled(func() s.Color { return tone.Raised }, func(at *ui.ScrollState) {
				q.fromTop(at)
				ui.ScrollView().TrackScroll(at).Style(s.Shrink(1), columnStyle, s.MaxHeight(func() s.Length {
					most := size.Get().Height * 0.38
					if q.pane && approval() {
						most = askWhole
					}
					if flows() {
						return s.Px(askWhole)
					}
					return s.Px(max(askText, min(most, left()-below.Get())))
				})).Children(func() {
					all := column(s.Padding(2, 18, 14, 18), s.Gap(12))
					words := all.Size()
					sized.words = func() float32 { return words.Get().Height }
					all.Children(func() {
						tallOf(column().Children(func() {
							ui.DynamicOn(func() bool { return a.scale() >= hugeText && approval() }, func(huge bool) {
								as := font.Sheet
								if huge {
									as = font.Name
								}
								txt(q.title, as, tone.Text).Role(ui.RoleHeading)
							})
						}), title)
						q.detail(12)
					})
				})
			}).Style(s.Shrink(1))
		}
		veiled(func() s.Color { return tone.Raised }, func(at *ui.ScrollState) {
			q.fromTop(at)
			ui.ScrollView().TrackScroll(at).Style(s.Shrink(1), columnStyle, s.MaxHeight(func() s.Length { return s.Px(max(askText, left())) })).Children(func() {
				text()
				answers()
			})
		}).Style(s.Shrink(1))
		ui.Watch(func() [2]float32 { return [2]float32{left(), below.Get()} }, func(_, _ [2]float32) {
			if a.saysWhy == askID(asks) {
				afterFrame(func() { in.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.End, NearestContainer: true}) })
			}
		})
	})
	a.footed(el)
	a.lightsAsk(el, q)
	return el
}

// nameLine is the height of one line of a name at text size 1.
const nameLine = 22

// nameRoom is the height of the Later button, which the first line of a name
// stands beside.
func (a *App) nameRoom() float32 { return max(touch, nameLine*a.scale()+20) }

// askWho says whose question a card has, and how many more wait. In the
// conversation of the same agent the title has the name already.
func (a *App) askWho(q *asked, more func() int, narrow func() bool) {
	name := func() string { return q.row().Name() }
	others := func() string {
		n := more()
		switch {
		case n == 0:
			return ""
		case (!q.near || q.pane) && narrow():
			return itoa(n) + " more"
		}
		return plural(n, "more question", "more questions")
	}
	fills := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0))
	drops := s.PaddingTop(func() float32 { return (a.nameRoom() - nameLine*a.scale()) / 2 })
	switch {
	case q.near && !q.pane:
		row(fills, drops, s.Wrap(true), s.GapX(10)).Children(func() {
			txt("Needs you", font.Name, tone.Need)
			txt(others, font.Line, tone.Text3).Style(tabular)
		})
	case q.near || q.here:
		large := func() bool { return a.scale() >= largeText || q.pane && narrow() }
		row(fills, s.PaddingTop(func() float32 {
			high := nameLine * a.scale()
			if large() && a.scale() < largeText && more() > 0 {
				high *= 2
			}
			return (a.nameRoom() - high) / 2
		}), s.Gap(func() float32 {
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
			lines := s.MaxLines(func() int {
				if large() {
					return 0
				}
				return 1
			})
			fits := s.Of(s.MinWidth(0), s.MaxWidth(s.Percent(100)), lines)
			txt(name, font.Name, tone.Text).Style(s.Shrink(1), fits)
			txt(others, font.Line, tone.Text3).Style(s.Shrink(20), fits)
		})
	default:
		column(fills, drops, s.PaddingBottom(10)).Children(func() {
			withMark(txt(name, font.Name, tone.Text), MarkWhole)
			txt(func() string {
				words := placeOf(q.row().Row)
				if n := more(); n > 0 {
					words += " · " + itoa(n) + noBreak + "more"
				}
				return words
			}, font.Line, tone.Text3)
		})
	}
}

func veiled(under func() s.Color, list func(at *ui.ScrollState)) ui.Element {
	at := ui.NewScrollState()
	return column(s.MinHeight(0), s.Position(s.Relative), s.Overflow(s.Clip)).Children(func() {
		list(at)
		ui.Show(func() bool { return at.MaxY() > at.Y()+1 }, func() {
			ui.DynamicOn(under, func(c s.Color) {
				ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(veilHigh), ui.GradientFill(ui.LinearGradient{From: c.Alpha(0), To: c, Angle: 180}))
			})
		})
	})
}

func (a *App) askWords(q *asked, open *ui.Signal[bool], opened func()) {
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
			ui.Show(func() bool { a.on(); return q.up(q.row().Row) }, func() {
				button(label, lookQuiet, func() {
					opened()
					q.toWrite = true
					open.Set(true)
				}).Style(s.MinHeight(touch), s.Padding(8, 16))
			})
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
