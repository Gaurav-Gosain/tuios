package phone

import (
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// readingAfter and readingUntil are how far the person scrolls up before the
// bars give their room to the text, and down before they come back.
const (
	readingAfter = 48
	readingUntil = 16
	// sideHeight is less than the height of a tablet. With large text, such a
	// window has one column, as wide as oneColumn for the choice of the layout.
	sideHeight = 500
	oneColumn  = 480
)

// inColumn keeps content as wide as the text of a conversation.
func (a *App) inColumn(content func()) {
	row(s.Justify(s.Center), s.NoShrink(true), s.PaddingX(margin)).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth)).Children(content)
	})
}

// talkPage is the conversation of one agent: its name, its plan, what was said
// and done, and the message box.
func (a *App) talkPage(r Route) {
	t := a.talkOf(r)
	a.followTalk(t)
	a.followQueue(t)
	a.followHelpers(t)
	newSlide().draw(func() { a.talkSides(t) })
}

// talkSides is the conversation, and beside it a step that shows in full.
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

// talkColumn is the conversation itself, beside a step that shows in full or
// alone.
func (a *App) talkColumn(t *talk) {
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
		column(slides(func() (float32, float32) { return 0, -bars.headGone() })).Children(func() { a.talkNotes(t) })
	})
	column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.PaddingBottom(clearOfEdge)).Children(func() {
		ui.Show(bodyReady.Get, func() { a.talkBody(t) })
	})
	bars.bottom(a, askRoom, func() { a.talkFoot(t, askRoom) })
	a.pickSheet(t)
	a.waitsSheet(t, routeTalk)
	a.helpersSheet(t)
	a.planSheet(t)
	a.commentsSheet(t)
}

// talkFoot is what stands at the end of the page: the first steps of an agent that
// starts, the questions and the message box.
func (a *App) talkFoot(t *talk, askRoom func() float32) {
	r, bars := t.r, t.bars
	ui.Show(func() bool {
		a.on()
		return !slices.ContainsFunc(t.conv.Blocks(), func(b appui.Block) bool {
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

// talkRoom is how much height the page of a conversation has for its text size.
type talkRoom int

const (
	roomFull talkRoom = iota
	// roomShort has room for the message box and little else.
	roomShort
	// roomLeast has room for the head and the message box.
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
	// faceStarts is an agent that starts: firstLines says how far it is.
	faceStarts
)

type talkState struct {
	face talkFace
	why  *whyNot
}

func (a *App) talkBody(t *talk) {
	ui.DynamicOn(func() talkState {
		a.on()
		switch {
		case (t.why == nil || t.why.wait) && (!t.conv.Loaded() || len(t.conv.Blocks()) == 0) && len(a.firstSteps(t.r)) > 0:
			return talkState{face: faceStarts}
		case t.why != nil:
			return talkState{faceWhy, t.why}
		case t.conv.Loaded() && len(t.conv.Blocks()) == 0 && !a.works(t.r):
			return talkState{face: faceEmpty}
		case t.conv.Loaded():
			return talkState{}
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

// talkInstead stands in place of the messages.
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

func (a *App) talkNotes(t *talk) {
	note := ui.NewMemo(func() string {
		a.on()
		switch {
		case !t.conv.Loaded() || t.why != nil:
			return ""
		case t.saved && a.isUp(t.r.Machine) && t.failed == "":
			return a.savedAge(t) + "The newest messages load now."
		case !a.isUp(t.r.Machine):
			return a.savedAge(t) + t.r.Machine + " is not connected. Messages that you send wait here."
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
			row(s.Gap(10), s.Padding(10, 14), s.MarginBottom(8), s.Radius(14), s.Background(tone.Well)).Children(func() {
				ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(tone.Need), s.NoShrink(true))
				txt(note, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		})
	})
}

// talkWords says what the agent does, in the words of Home, and where it runs.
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

// contextLeast is the percent of the context that is left when the head begins
// to say it.
const contextLeast = 25

// contextLeft says how much of its context the agent at r has left, when it is
// little.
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
	bars, second := t.bars, ui.NewSignal(float32(0))
	round := s.Of(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center))
	head := row(s.NoShrink(true), s.Gap(4), s.PaddingLeft(8), s.PaddingRight(8), s.MinHeight(68), slides(func() (float32, float32) { return 0, -bars.nameGone() / 2 }))
	tallOf(head, bars.name)
	head.Children(func() {
		ui.Show(func() bool { return a.goesBack() }, func() {
			tap("Back", func() { a.back() }).Style(round).Children(func() { Icon("chevron-left", 22, tone.Text) })
		}, func() { ui.Box().Style(s.Width(8)) })
		ui.Box().Style(s.NoShrink(true), s.Scale(func() float32 { return 1 - bars.small.Get()*(1-smallTile) }), slides(func() (float32, float32) { return -bars.small.Get() * bigTile * (1 - smallTile) / 2, 0 })).Children(func() {
			ui.DynamicOn(func() headTile { return headTile{r.Harness, state.Get(), a.pageTone()} }, func(h headTile) { a.tileOf(r, h.harness, bigTile, h.state, h.under).Style(a.arrives(r, headIcon)) })
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingLeft(4), slides(func() (float32, float32) { return -bars.small.Get() * bigTile * (1 - smallTile), 0 })).Children(func() {
			column(slides(func() (float32, float32) { return 0, bars.small.Get() * second.Get() / 2 })).Children(func() {
				line(name, font.Header, tone.Text).Role(ui.RoleHeading).Style(a.arrives(r, headName))
			})
			tallOf(line(words, font.Line, tone.Text2).AccessHidden(t.reading.Get).Style(tabular, s.Opacity(bars.fades), s.TextColor(func() s.Color {
				a.on()
				if a.contextLeft(r) != "" {
					return tone.Need
				}
				return tone.Text2
			})), second)
		})
		terminal := func() { a.showTerminal(r) }
		there := func() bool { a.on(); return !a.gone(r) }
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
		a.menu("Conversation menu", round, func() []choice {
			out := []choice{
				{icon: "file-pen", label: "Changes", run: a.over(r, routeReview)},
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

// agentChoices are more choices of the menu of an agent. A screen that adds
// something to do with an agent puts it here.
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

// over opens another page about the agent at r.
func (a *App) over(r Route, kind routeKind) func() {
	return func() {
		to := r
		to.Kind, to.Title = kind, a.nameAt(r)
		a.Open(to, false)
	}
}

func (a *App) showTerminal(r Route) { a.over(r, routePane)() }

// goesBack reports whether a page has something under it. On a tablet the list
// of Home stays beside its first page.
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

func (a *App) talkList(t *talk) {
	type listShape struct {
		turnShape
		helpers bool
	}
	shape := ui.NewMemo(func() listShape {
		a.on()
		row := a.rowAt(t.r)
		works := row.State == dc.AgentWorking && a.isUp(t.r.Machine)
		asks := row.State == dc.AgentNeedsInput || row.Item != nil && appui.NeedsItem(row.Item)
		return listShape{turnShape{t.rowRevision, t.folds, works, asks}, len(a.helpersOf(t.r)) > 0}
	})
	turns := ui.NewMemoFunc(func() []turn {
		s := shape.Get()
		list := t.turns(s.works, s.asks)
		if s.helpers {
			list = append(slices.Clip(list), turn{key: helpersKey, kind: rowHelpers})
		}
		return list
	}, slices.Equal)
	column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		sc := ui.NewScrollState()
		t.list = ui.List(turns, func(x turn) string { return x.key }, func(x turn, r ui.ListRow) { a.turnRow(t, x, r) }).FollowEnd().EstimatedRowHeight(96).Overscan(rowsUnderBars)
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
			a.messageMarks(t, turns)
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), slides(func() (float32, float32) { return 0, t.bars.footGone() })).Children(func() { a.latestButton(t, turns) })
			a.olderNote(t)
		})
	})
}

// savedAge says how old a conversation is that comes from the device.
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

// goToAnswer shows the start of the answer when a turn ends while the person
// reads at the end.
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

// readingMode gives the room of the bars to the text while the person scrolls
// back on a phone. A touch, or scrolling on, brings them back. The list learns
// the height of a row when it comes into view, which moves the place of all
// others: that is no scroll of the person.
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
	t.list.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled {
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
	t.marks.current, t.marks.previous = "", ""
	t.reading.Set(false)
	if t.list != nil {
		t.list.ScrollToEnd()
	}
}

// latestButton goes to the end, and counts what came while the person read
// further up.
func (a *App) latestButton(t *talk, turns *ui.Memo[[]turn]) {
	seen := ui.NewSignal("")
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
	ui.Show(func() bool { return !t.list.AtEnd() && len(turns.Get()) > 0 }, func() {
		away := s.Of(s.Opacity(0), s.Translate(0, 10))
		row(ui.Animate(&ui.Transition{Animation: barMove}), s.Enter(away), s.Exit(away), s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(8), s.Justify(s.Center)).PassThrough(true).Children(func() {
			tap("Jump to the latest message", func() { a.toLatest(t) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(22), s.Padding(0, 18, 0, 14), s.Gap(6), raisedStyle).Children(func() {
				Icon("arrow-down", 16, tone.Text2)
				txt(label, font.Header, tone.Text).Style(s.FontFeatures("cv11, ss01, tnum"))
			})
		})
	})
}
