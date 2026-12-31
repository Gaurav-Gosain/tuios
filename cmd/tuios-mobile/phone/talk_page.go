package phone

import (
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	readingAfter = 48
	readingUntil = 16
	sideHeight   = 500
	oneColumn    = 480
)

func (a *App) inColumn(content func()) {
	row(s.Justify(s.Center), s.NoShrink(true), s.PaddingX(margin)).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth)).Children(content)
	})
}

func (a *App) talkPage(r Route) {
	t := a.talkOf(r)
	a.followTalk(t)
	a.followQueue(t)
	a.followHelpers(t)
	newSlide().draw(nil, func() { a.talkSides(t) })
}

func (a *App) talkSides(t *talk) {
	row(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		page := column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
		t.page = page.Size().Get
		page.Children(func() { a.talkColumn(t) })
		ui.DynamicOn(func() string {
			a.on()
			if a.wide() {
				return t.beside
			}
			return ""
		}, func(key string) {
			if key == "" {
				return
			}
			leave := func() { a.change(func() { t.beside = "" }) }
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Margin(pageGap, pageGap, pageGap, 0), s.Radius(pageRadius-pageGap), s.Overflow(s.Clip), raisedStyle).Children(func() {
				ui.Shortcut(0, ui.KeyBack, leave)
				a.stepFull(t, key, leave)
			})
		})
	})
}

func (a *App) talkColumn(t *talk) {
	t.helperRowAtOpen = len(a.helpersOf(t.r)) > 0
	bars := newTalkBars(t)
	askRoom := func() float32 { return max(0, t.page().Height-bars.head.Get()) }
	bodyReady := ui.NewSignal(false)
	dead := false
	ui.OnCleanup(func() { dead = true })
	ui.AfterFrame(func() {
		if !dead {
			bodyReady.Set(true)
		}
	})
	bars.top(a, func() {
		a.talkHead(t)
		bars.leaves(bars.plan, 0).Children(func() {
			ui.Show(func() bool {
				room := a.roomOf(t)
				return room != roomLeast && (room != roomShort || !a.keyboardUp())
			}, func() { a.planLine(t) })
		})
	})
	column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.PaddingBottom(clearOfEdge)).Children(func() {
		ui.Show(func() bool { return bodyReady.Get() && a.flight.Get() != headOf(t.r) }, func() { a.talkBody(t) })
	})
	bars.bottom(a, askRoom, func() { a.talkFoot(t, askRoom) })
	a.pickSheet(t)
	a.waitsSheet(t, routeTalk)
	a.helpersSheet(t)
	a.planSheet(t)
	a.commentsSheet(t)
}

func (a *App) talkFoot(t *talk, askRoom func() float32) {
	r, bars := t.r, t.bars
	column(slides(func() (float32, float32) { return 0, bars.footGone() })).Children(func() { a.talkNotes(t) })
	ui.Show(func() bool {
		a.on()
		return a.startInTalk() && a.note.Get().start == r.key() || !slices.ContainsFunc(t.conv.Blocks(), func(b appui.Block) bool {
			return b.Kind != appui.BlockPrompt && b.Kind != appui.BlockNote && b.Kind != appui.BlockImage
		})
	}, func() { a.inColumn(func() { a.firstLines(t.r) }) })
	var asks, shows func() bool
	aside := func() bool {
		a.on()
		return a.roomOf(t) == roomLeast && a.keyboardUp() && !asksAt(a.machineOf(r.Machine), r)
	}
	column(s.NoShrink(true), slides(func() (float32, float32) { return 0, bars.footGone() }), s.MaxHeight(func() s.Length {
		if aside() {
			return s.Px(0)
		}
		return s.Px(noLimit)
	}), s.Overflow(func() s.OverflowMode {
		if aside() {
			return s.Clip
		}
		return s.Visible
	})).AccessHidden(aside).IgnoreInput(aside).Children(func() { asks, shows = a.askOver(func() Route { return r }, askRoom, nil) })
	ui.Watch(func() bool { return shows() && !aside() }, func(on, _ bool) { t.asking.Set(on) })
	ui.Show(func() bool { return !asks() }, func() { a.compose(t, bars) }, func() { a.underAsk() })
}

type talkRoom int

const (
	roomFull talkRoom = iota
	roomShort
	roomLeast
)

const (
	shortPage = 470
	leastPage = 300
	noLimit   = 1 << 16
)

func (a *App) roomOf(t *talk) talkRoom {
	switch h := t.page().Height / a.scale(); {
	case h <= 0, h >= shortPage:
		return roomFull
	case h >= leastPage:
		return roomShort
	}
	return roomLeast
}

type talkFace int

const (
	faceTalk talkFace = iota
	faceWhy
	faceEmpty
	faceAway
	faceFailed
	faceLoading
	faceStarts
)

type talkState struct {
	agent dc.Expect
	face  talkFace
	why   *whyNot
}

func (a *App) talkBody(t *talk) {
	ui.DynamicOn(func() talkState {
		a.on()
		switch {
		case (t.why == nil || t.why.wait) && (!t.conv.Loaded() || len(t.conv.Blocks()) == 0) && len(a.firstSteps(t.r)) > 0:
			return talkState{face: faceStarts}
		case t.why != nil:
			return talkState{face: faceWhy, why: t.why}
		case t.conv.Loaded() && len(t.conv.Blocks()) == 0 && !a.works(t.r):
			return talkState{face: faceEmpty}
		case t.conv.Loaded():
			return talkState{agent: t.seen}
		case !a.isUp(t.r.Machine):
			return talkState{face: faceAway}
		case t.failed != "":
			return talkState{face: faceFailed}
		}
		return talkState{face: faceLoading}
	}, func(now talkState) {
		t.list = nil
		if now.face == faceTalk {
			a.talkList(t)
			return
		}
		t.bars.between().Children(func() { a.talkInstead(t, now) })
	})
}

func (a *App) talkInstead(t *talk, now talkState) {
	switch now.face {
	case faceStarts:
		ui.Box().Style(s.Grow(1))
	case faceWhy:
		a.talkRefused(t, *now.why, true)
	case faceEmpty:
		middle(func() {
			txt("No messages yet.", font.Name, tone.Text)
			txt("Send the first message below.", font.Line, tone.Text2)
		})
	case faceAway:
		a.talkRefused(t, whyNot{title: t.r.Machine + " is not connected.", body: "The conversation shows here when it connects again."}, false)
	case faceFailed:
		a.talkRefused(t, whyNot{title: "The conversation did not load.", body: "The app tries again."}, true)
	case faceLoading:
		column(s.Width(s.Fill), s.MaxWidth(talkWidth), s.AlignSelf(s.Center), s.Padding(24, margin)).Children(func() { waits("Loading the conversation", false) })
	}
}

func middle(content func()) {
	column(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(24)).Children(content)
}

func offlineTalk(machine string) string {
	return machine + " is not connected. Messages that you send wait here."
}

func (a *App) talkNotes(t *talk) {
	note := ui.NewMemo(func() string {
		a.on()
		switch {
		case !t.conv.Loaded() || t.why != nil:
			return ""
		case t.saved && a.isUp(t.r.Machine) && t.failed == "":
			return a.savedAge(t) + "The newest messages load now."
		case !a.isUp(t.r.Machine):
			if t.saved {
				return a.savedAge(t) + offlineTalk(t.r.Machine)
			}
			return ""
		case t.failed != "":
			return "New messages did not load. The app tries again."
		}
		return ""
	})
	ui.Show(func() bool {
		a.on()
		return note.Get() != "" && (a.roomOf(t) == roomFull || a.isUp(t.r.Machine) && !a.keyboardUp())
	}, func() {
		a.inColumn(func() {
			row(s.Gap(12), s.Padding(12, 16), s.MarginBottom(8), s.Radius(16), s.Background(tone.Well)).Children(func() {
				ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(tone.Need), s.NoShrink(true))
				txt(note, font.Line, tone.Text2).Role(ui.RoleStatus).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		})
	})
}

func (a *App) talkWords(t *talk) (string, lamp) {
	r := t.r
	row := a.rowAt(r)
	m := a.machineOf(r.Machine)
	place := r.Session
	switch {
	case place == "":
		place = r.Machine
	case a.lay.Get().Width >= appui.Expanded:
		place += " on " + r.Machine
	case a.sessionsNamed(r.Session) > 1:
		place = meta(r.Session, r.Machine)
	case a.scale() >= largeText:
		place = ""
	}
	say := func(word string) string {
		if place == "" {
			return word
		}
		return word + " · " + place
	}
	switch {
	case m != nil && m.Status.State == dc.TransportConnecting:
		return say("Connecting"), lampOff
	case m == nil || !m.Up():
		return say("Not connected"), lampOff
	case row.Agent == nil:
		return say("Closed"), lampOff
	}
	a.clock.Get()
	l := lampOf(row)
	switch {
	case l == lampErr:
		return say("Stopped"), l
	case l == lampNeed:
		if a.lay.Get().Width < appui.Expanded {
			return say("Needs you"), l
		}
		return say("Waiting for you"), l
	case row.Agent.QuietSince != 0 && a.quietNote(row) != "":
		return say(a.quietNote(row)), l
	case l == lampOff:
		return say("No news"), l
	case l == lampWork:
		return say("Working " + Age(a.now(), row.Since, true)), l
	case appui.GroupOf(*row.Agent, row.Item) == appui.GroupDone:
		return say("Finished"), l
	}
	return say("Ready"), l
}

const contextLeast = 25

func (a *App) contextLeft(r Route) string {
	ag := a.rowAt(r).Agent
	if ag == nil || ag.State == dc.AgentNeedsInput || ag.Context == nil || ag.Context.Percent == nil || !a.isUp(r.Machine) {
		return ""
	}
	if left := 100 - *ag.Context.Percent; left < contextLeast {
		return itoa(max(left, 0)) + "% of the context left"
	}
	return ""
}

func (a *App) talkHead(t *talk) {
	r := t.r
	name := func() string {
		a.on()
		return a.nameAt(r)
	}
	words := ui.NewMemo(func() string {
		a.on()
		if left := a.contextLeft(r); left != "" {
			return left
		}
		w, _ := a.talkWords(t)
		return w
	})
	state := ui.NewMemo(func() lamp {
		a.on()
		_, l := a.talkWords(t)
		return l
	})
	bars := t.bars
	round := s.Of(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center))
	gap := func() float32 {
		if a.lay.Get().Width < appui.Expanded {
			return 0
		}
		return 4
	}
	head := row(s.NoShrink(true), s.Gap(gap), s.PaddingX(func() float32 { return 4 + gap() }), s.MinHeight(64))
	tallOf(head, bars.name)
	head.Children(func() {
		ui.Show(func() bool { return a.goesBack() }, func() {
			tap("Back", func() { a.back() }).Style(round).Children(func() { Icon("chevron-left", 22, tone.Text) })
		}, func() { ui.Box().Style(s.Width(8)) })
		ui.Box().Style(s.NoShrink(true), slides(func() (float32, float32) { return 0, -bars.trim() / 2 })).Children(func() {
			ui.DynamicOn(func() headTile { return headTile{r.Harness, state.Get(), a.pageTone()} }, func(h headTile) { a.tileOf(r, h.harness, bigTile, h.state, h.under).Style(a.arrives(r, headIcon)) })
			if !t.helperRowAtOpen {
				helpers := ui.NewMemo(func() crew { a.on(); return crewOf(a.helpersOf(r), t.asking.Get()) })
				total := func() int { c := helpers.Get(); return c.busy() + c.done + c.held }
				ui.Show(func() bool { return total() > 0 }, func() {
					tap(func() string { return helpers.Get().String() }, func() { t.helpers.Set(true) }).Expanded(t.helpers.Get).Style(s.Position(s.Absolute), s.Size(s.Px(48)), s.Right(-4), s.Bottom(-4), s.Align(s.End), s.Justify(s.End)).Children(func() {
						row(s.PaddingX(5), s.MinHeight(20), s.Radius(10), s.Background(tone.PrimBg), s.Gap(3)).Children(func() {
							Icon("users", 12, tone.PrimFg)
							line(func() string { return itoa(total()) }, font.Small, tone.PrimFg).Style(tabular)
						})
					})
				})
			}
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingLeft(8), s.PaddingTop(func() float32 {
			return max(0, compactHead-(font.Header.Line+font.Line.Line)*a.scale())
		})).Children(func() {
			txt(name, font.Header, tone.Text).Role(ui.RoleHeading).Style(a.arrives(r, headName), s.SingleLine(true)).TruncateMiddle()
			txt(words, font.Line, tone.Text2).Label(func() string {
				a.on()
				if !a.isUp(r.Machine) {
					return offlineTalk(r.Machine)
				}
				return words.Get()
			}).AccessHidden(t.reading.Get).Style(s.SingleLine(true), tabular, ui.Animate(colorMove), s.Opacity(func() float32 {
				if a.flight.Get() == headOf(r) {
					return 0
				}
				return bars.fades()
			}), s.TextColor(func() s.Color {
				a.on()
				if a.contextLeft(r) != "" {
					return tone.Need
				}
				return tone.Text2
			}))
		})
		terminal := func() { a.showTerminal(r) }
		there := func() bool { a.on(); return !a.gone(r) }
		ui.Show(func() bool { return t.page().Width >= 384 && a.scale() < largeText && there() }, func() {
			tap("Review changes", a.over(r, routeReview)).Style(round).Children(func() { Icon("file-pen", 21, tone.Text2) })
		})
		ui.Show(func() bool { return there() && a.lay.Get().Width >= appui.Expanded }, func() {
			tap("Terminal", terminal).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.MinHeight(48), s.Radius(24), s.PaddingX(14), s.Gap(9)).Children(func() {
				Icon("terminal", 19, tone.Text2)
				txt("Terminal", font.Header, tone.Text)
			})
		}, func() {
			ui.Show(func() bool { return there() && a.scale() < hugeText }, func() {
				tap("Terminal", terminal).Style(round).Children(func() { Icon("terminal", 21, tone.Text2) })
			})
		})
		a.conversationMenu(t, round, func() []choice {
			out := []choice{
				{icon: "file-pen", label: "Changes", run: a.over(r, routeReview)},
				{icon: "search", label: "Find in conversation", run: func() { t.finding.Set(true) }},
				{icon: "history", label: "Checkpoints", run: a.over(r, routeCheckpoints)},
				{icon: "mail", label: "Messages", run: a.over(r, routeThread)},
			}
			if a.lay.Peek().Width < appui.Expanded && ui.Untrack(a.scale) >= hugeText && !a.gone(r) {
				out = append([]choice{{icon: "terminal", label: "Terminal", run: terminal}}, out...)
			}
			return append(out, a.agentChoices(r)...)
		})
	})
}

func (a *App) agentChoices(r Route) []choice {
	var out []choice
	if a.canPreview() {
		out = append(out, choice{icon: "monitor", label: "Preview", run: a.over(r, routePreview)})
	}
	if r.Window != "" {
		m := a.muteAct(r, a.nameAt(r))
		out = append(out, choice{icon: m.icon, label: m.name, run: m.run})
	}
	return out
}

func (a *App) over(r Route, kind routeKind) func() {
	return func() {
		to := r
		to.Kind, to.Title = kind, a.nameAt(r)
		a.Open(to, false)
	}
}

func (a *App) showTerminal(r Route) { a.over(r, routePane)() }

func (a *App) goesBack() bool {
	t := a.tab.Get()
	return !a.hasList() || t != TabHome || a.alone() || len(a.routers[t].History()) > 2
}

func (a *App) talkRefused(t *talk, w whyNot, up bool) {
	r := t.r
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), columnStyle).Children(func() {
		row(s.Justify(s.Center), s.Padding(40, margin, 32, margin)).Children(func() {
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth)).Children(func() {
				column(s.MaxWidth(whyWidth), s.Gap(12)).Children(func() {
					txt(w.title, font.Card, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.3))
					if w.body != "" {
						txt(w.body, font.Body, tone.Text2)
					}
					if len(w.setting) > 0 {
						a.settingBox(w)
					}
					if w.after != "" {
						txt(w.after, font.Body, tone.Text2)
					}
					row(s.Gap(12), s.Wrap(true), s.PaddingTop(12)).Children(func() {
						if !up {
							button("Try again", lookMain, func() { a.B.Retry(r.Machine) })
							return
						}
						if w.grant && len(w.missing) > 0 && a.Hooks.AskAccess != nil {
							button("Ask "+r.Machine, lookMain, func() { go a.requestAccess(r.Machine, w.missing) })
							button("Open terminal", lookPlain, func() { a.showTerminal(r) })
						} else {
							button("Open terminal", lookMain, func() { a.showTerminal(r) })
						}
						button(func() string {
							a.on()
							if t.busy {
								return "Trying"
							}
							return "Try again"
						}, lookPlain, func() {
							if !t.busy {
								a.change(func() {
									t.again, t.retryAt = true, time.Time{}
									t.round++
								})
							}
						})
					})
				})
			})
		})
	})
}

func (a *App) turnShape(t *talk) turnShape {
	row := a.rowAt(t.r)
	works := row.State == dc.AgentWorking
	asks := row.State == dc.AgentNeedsInput || row.Item != nil && appui.NeedsItem(row.Item)
	return turnShape{t.rowRevision, t.folds, works, asks}
}

func (a *App) talkList(t *talk) {
	type listShape struct {
		turnShape
		helpers bool
	}
	shape := ui.NewMemo(func() listShape {
		a.on()
		return listShape{a.turnShape(t), t.helperRowAtOpen && len(a.helpersOf(t.r)) > 0}
	})
	turns := ui.NewMemoFunc(func() []turn {
		s := shape.Get()
		list := t.turns(s.works, s.asks)
		if s.helpers {
			list = append(slices.Clip(list), turn{key: helpersKey, kind: rowHelpers})
		}
		return list
	}, slices.Equal)
	a.findInTalk(t, turns)
	column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		sc := t.place
		if sc == nil {
			sc = ui.NewScrollState()
		}
		t.list = ui.List(turns, func(x turn) string { return x.key }, func(x turn, r ui.ListRow) { a.turnRow(t, x, r) }).FollowEnd().EstimatedRowHeight(96).Overscan(0)
		if t.place != nil {
			t.list.HoldPlace()
		}
		list := t.list
		ui.OnCleanup(func() {
			if t.list == list && t.conv.Loaded() {
				if ui.Untrack(list.AtEnd) {
					t.place, t.lastSeen = nil, ""
				} else {
					t.place = sc
				}
			}
		})
		t.list.Style(s.Grow(1), s.Basis(0), s.Padding(t.bars.room)).TrackScroll(sc).KeyboardDismiss()
		ui.Watch(t.bars.room, func(in, _ s.Edges) {
			t.list.ScrollbarInsets(in)
			if ui.Untrack(t.list.AtEnd) {
				t.list.ScrollToEnd()
			}
		})
		a.readOlder(t)
		a.goToAnswer(t, turns)
		a.readingMode(t, sc)
		t.bars.over().Children(func() {
			a.messageMarks(t, turns, sc)
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), slides(func() (float32, float32) { return 0, t.bars.footGone() })).Children(func() { a.latestButton(t, turns) })
			a.olderNote(t)
		})
	})
}

func (a *App) savedAge(t *talk) string {
	if !t.saved || len(t.conv.Entries) == 0 {
		return ""
	}
	at := t.conv.Entries[len(t.conv.Entries)-1].At
	if at <= 0 {
		return ""
	}
	a.clock.Get()
	return "Saved " + clockOf(a.now(), at) + ". "
}

func (a *App) goToAnswer(t *talk, turns *ui.Memo[[]turn]) {
	follows, ends := false, false
	ui.Watch(func() [2]bool { a.on(); return [2]bool{a.works(t.r), t.list.AtEnd()} }, func(now, was [2]bool) {
		if now[0] {
			follows, ends = now[1], false
		} else if was[0] {
			ends = follows
		}
	})
	ui.Watch(func() uint64 {
		a.on()
		list := turns.Get()
		if a.works(t.r) || len(list) == 0 {
			return 0
		}
		for i := len(list) - 1; i >= 0 && !list[i].begins(); i-- {
			if list[i].kind == rowFoot {
				return list[i].sig
			}
		}
		return 0
	}, func(sig, _ uint64) {
		if sig == 0 || !ends {
			return
		}
		ends = false
		list := turns.Peek()
		at := len(list) - 1
		for at >= 0 && list[at].kind != rowFoot {
			at--
		}
		for at > 0 && list[at-1].kind != rowStep && list[at-1].kind != rowWork && !list[at-1].begins() {
			at--
		}
		t.list.ScrollTo(at, s.Start)
	})
}

func (a *App) readingMode(t *talk, sc *ui.ScrollState) {
	far, round, seen := float32(0), t.round, 0
	ui.Watch(func() [2]float32 { return [2]float32{sc.Y(), sc.MaxY()} }, func(at, was [2]float32) {
		d, grew := at[0]-was[0], at[1]-was[1]
		first, _ := t.list.Visible()
		up, down := first < seen, first > seen
		seen = first
		if round != t.round || grew != 0 && !up && !down || a.isWide() {
			round = t.round
			return
		}
		if grew != 0 && up {
			d -= grew
		}
		if far*d < 0 {
			far = 0
		}
		far += d
		switch on := t.reading.Peek(); {
		case !on && far <= -readingAfter:
			t.reading.Set(true)
			far = 0
		case on && (far >= readingUntil || at[1]-at[0] < 2):
			t.reading.Set(false)
			far = 0
		}
	})
	var down ui.Point
	list, reveal := t.list, t.bars.reveal
	ui.Watch(reveal.Get, func(at, was float32) {
		list.ScrollBy(at - was)
	})
	list.ObserveInput(func(ev ui.InputEvent) {
		list.Overscan(rowsUnderBars)
		if ev.Kind == ui.InputPointerDown {
			reveal.Stop()
			down = ui.Point{X: ev.X, Y: ev.Y}
		}
		if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled && abs(ev.X-down.X) < fingerSlop && abs(ev.Y-down.Y) < fingerSlop {
			t.reading.Set(false)
			far = 0
		}
	})
	ui.OnCleanup(func() { t.reading.Set(false) })
}

func (a *App) olderNote(t *talk) {
	ui.Show(func() bool {
		a.on()
		if !t.busy || t.conv.Older() == "" {
			return false
		}
		first, last := t.list.Visible()
		return last > first && first <= talkNearTop
	}, func() {
		row(s.Position(s.Absolute), s.Top(8), s.Left(0), s.Right(0), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
			row(s.MinHeight(34), s.PaddingX(14), s.Gap(8), s.Radius(17), raisedStyle).Role(ui.RoleStatus).Children(func() {
				ui.Spinner().Style(s.TextColor(tone.Text3), s.FontSize(11))
				txt("Loading older messages", font.Small, tone.Text2)
			})
		})
	})
}

func (a *App) toLatest(t *talk) {
	t.bars.reveal.Stop()
	t.ignoreMomentum = true
	t.marks.current, t.marks.previous = "", ""
	t.reading.Set(false)
	if t.list != nil {
		t.list.ScrollToEnd()
	}
}

func (a *App) latestButton(t *talk, turns *ui.Memo[[]turn]) {
	seen := ui.NewSignal(t.lastSeen)
	ui.Watch(func() string {
		list := turns.Get()
		if len(list) == 0 || !t.list.AtEnd() {
			return ""
		}
		for i := len(list) - 1; i > 0; i-- {
			if !list[i].apart() {
				return list[i].key
			}
		}
		return list[0].key
	}, func(k, _ string) {
		if k != "" {
			t.lastSeen = k
			seen.Set(k)
		}
	})
	label := func() string {
		list, k := turns.Get(), seen.Get()
		n := 0
		for i := len(list) - 1; i >= 0 && list[i].key != k; i-- {
			if !list[i].apart() {
				n++
			}
		}
		if n > 0 && n < len(list) {
			return itoa(n) + " new"
		}
		return "Latest"
	}
	ui.Show(func() bool { return seen.Get() != "" && !t.list.AtEnd() && len(turns.Get()) > 0 }, func() {
		away := s.Of(s.Opacity(0), s.Translate(0, 8))
		row(ui.Animate(&ui.Transition{Animation: barMove}), s.Enter(away), s.Exit(away), s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.PaddingBottom(8), s.Justify(s.Center)).PassThrough(true).Children(func() {
			t.bars.ground(a, func() float32 { return 0 }, false)
			tap("Jump to the latest message", func() { a.toLatest(t) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(22), s.Padding(0, 16, 0, 12), s.Gap(8), raisedStyle).Children(func() {
				Icon("arrow-down", 20, tone.Accent)
				txt(label, font.Line, tone.Text).Style(tabular, s.FontWeight(600))
			})
		})
	})
}
