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
	a.talkHead(t)
	ui.Show(func() bool { return !t.reading.Get() }, func() { a.planLine(t) })
	a.talkNotes(t)
	column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() { a.talkBody(t) })
	a.askHere(t)
	a.compose(t)
}

// askHere is the question of the agent over the message box.
func (a *App) askHere(t *talk) {
	ask := ui.NewMemo(func() string {
		a.on()
		it := a.rowAt(t.r).Item
		if it == nil || !appui.NeedsItem(it) || it.Kind == dc.AttentionErrored {
			return ""
		}
		return it.ID
	})
	ui.Show(func() bool { return ask.Get() != "" }, func() {
		a.inColumn(func() {
			tap("Open the question", func() {
				to := t.r
				to.Kind, to.Label = routeItem, ask.Peek()
				a.Open(to, false)
			}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(56), s.Padding(10, 14, 10, 16), s.MarginTop(8), s.Radius(20), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Children(func() {
				ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
				txt(func() string {
					a.on()
					row := a.rowAt(t.r)
					if row.Item == nil {
						return ""
					}
					return row.Line()
				}, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(2), s.TextAlign(s.Start))
				Icon("chevron-right", 18, tone.Text3)
			})
		})
	})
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
		switch now.face {
		case faceTalk:
			a.talkList(t)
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
			middle(func() {
				ui.Spinner().Style(s.TextColor(tone.Text3))
				txt("Loading the conversation", font.Line, tone.Text2)
			})
		}
	})
	ui.Show(func() bool {
		a.on()
		return !slices.ContainsFunc(t.conv.Blocks(), func(b appui.Block) bool { return b.Kind != appui.BlockPrompt && b.Kind != appui.BlockImage })
	}, func() { a.inColumn(func() { a.firstLines(t.r) }) })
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
		case !a.isUp(t.r.Machine):
			return t.r.Machine + " is not connected. Messages that you send wait here."
		case t.failed != "":
			return "New messages did not load. The app tries again."
		}
		return ""
	})
	ui.Show(func() bool { return note.Get() != "" }, func() {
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
	if a.lay.Get().Width >= appui.Expanded || place == "" {
		place = meta(r.Session, r.Machine)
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
		return say("Needs you"), l
	case l == lampWork:
		return say("At work " + Age(a.now(), row.Since, true)), l
	case appui.GroupOf(*row.Agent, row.Item) == appui.GroupDone:
		return say("Finished"), l
	}
	return say("Ready"), l
}

func (a *App) talkHead(t *talk) {
	r := t.r
	name := func() string {
		a.on()
		return a.nameAt(r)
	}
	words := ui.NewMemo(func() string {
		a.on()
		w, _ := a.talkWords(t)
		return w
	})
	state := ui.NewMemo(func() lamp {
		a.on()
		_, l := a.talkWords(t)
		return l
	})
	short := t.reading.Get
	size := func() s.Length {
		if short() {
			return s.Px(touch)
		}
		return s.Px(48)
	}
	round := s.Of(s.Width(size), s.Height(size), s.Radius(24), s.Align(s.Center), s.Justify(s.Center))
	row(s.NoShrink(true), s.Gap(8), s.PaddingLeft(8), s.PaddingRight(margin), s.MinHeight(func() s.Length {
		if short() {
			return s.Px(touch)
		}
		return s.Px(68)
	})).Children(func() {
		ui.Show(func() bool { return a.goesBack() }, func() {
			tap("Back", func() { a.back() }).Style(round).Children(func() { Icon("chevron-left", 22, tone.Text) })
		}, func() { ui.Box().Style(s.Width(8)) })
		ui.Show(short, func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color { return state.Get().color() }))
		}, func() {
			ui.DynamicOn(func() lamp { return state.Get() }, func(l lamp) { tile(r.Harness, 32, l, tone.Ground) })
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingLeft(4)).Children(func() {
			line(name, font.Header, tone.Text).Role(ui.RoleHeading)
			ui.Show(func() bool { return !short() }, func() {
				line(words, font.Line, tone.Text2).Style(s.FontFeatures("cv11, ss01, tnum"))
			})
		})
		terminal := func() { a.showTerminal(r) }
		ui.Show(func() bool { return a.lay.Get().Width >= appui.Expanded }, func() {
			tap("Terminal", terminal).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.MinHeight(48), s.Radius(24), s.PaddingX(18), s.Gap(9), s.Background(tone.Fill)).Children(func() {
				Icon("terminal", 19, tone.Text2)
				txt("Terminal", font.Header, tone.Text)
			})
		}, func() {
			ui.Show(func() bool { return a.scale() < hugeText }, func() {
				tap("Terminal", terminal).Style(round, s.Background(tone.Fill)).Children(func() { Icon("terminal", 21, tone.Text2) })
			})
		})
		a.menu("Conversation menu", s.Of(round, s.Background(tone.Fill)), func() []choice {
			out := []choice{
				{icon: "file-pen", label: "Changes", run: a.over(r, routeReview)},
				{icon: "history", label: "Checkpoints", run: a.over(r, routeCheckpoints)},
				{icon: "mail", label: "Messages", run: a.over(r, routeThread)},
			}
			if a.canPreview() {
				out = append(out, choice{icon: "monitor", label: "Preview", run: a.over(r, routePreview)})
			}
			if a.lay.Peek().Width < appui.Expanded && ui.Untrack(a.scale) >= hugeText {
				out = append([]choice{{icon: "terminal", label: "Terminal", run: terminal}}, out...)
			}
			return append(out, a.agentChoices(r)...)
		})
	})
}

// agentChoices are more choices of the menu of an agent. A screen that adds
// something to do with an agent puts it here.
func (a *App) agentChoices(Route) []choice { return nil }

func (a *App) canPreview() bool { return a.Hooks.AskWeb != nil && a.Hooks.OpenPage != nil }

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
	return !a.wide() || t != TabHome || a.alone() || len(a.routers[t].History()) > 2
}

func (a *App) talkRefused(t *talk, w whyNot, up bool) {
	r := t.r
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), columnStyle).Children(func() {
		row(s.Justify(s.Center), s.Padding(40, margin, 32, margin)).Children(func() {
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth), s.Gap(12), s.PaddingRight(func() float32 {
				if a.isWide() {
					return talkWidth - 520
				}
				return 0
			})).Children(func() {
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
}

func (a *App) talkList(t *talk) {
	turns := ui.NewMemoFunc(func() []turn {
		a.on()
		row := a.rowAt(t.r)
		return t.turns(row.State == dc.AgentWorking && a.isUp(t.r.Machine), row.State == dc.AgentNeedsInput || row.Item != nil && appui.NeedsItem(row.Item))
	}, slices.Equal)
	column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		sc := ui.NewScrollState()
		t.list = ui.List(turns, func(x turn) string { return x.key }, func(x turn, r ui.ListRow) { a.turnRow(t, x, r) }).FollowEnd().EstimatedRowHeight(96)
		t.list.Style(s.Grow(1), s.Basis(0), s.Padding(8, 0, 12, 0)).TrackScroll(sc).KeyboardDismiss()
		a.readOlder(t)
		a.readingMode(t, sc)
		a.messageMarks(t)
		a.latestButton(t, turns)
		a.olderNote(t)
	})
}

// readingMode gives the room of the bars to the text while the person scrolls
// back on a phone. A touch, or scrolling on, brings them back.
func (a *App) readingMode(t *talk, sc *ui.ScrollState) {
	far, round := float32(0), t.round
	ui.Watch(func() [2]float32 { return [2]float32{sc.Y(), sc.MaxY()} }, func(at, was [2]float32) {
		d := at[0] - was[0]
		if round != t.round || at[1] != was[1] || a.isWide() {
			round = t.round
			return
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
			row(s.MinHeight(34), s.PaddingX(14), s.Gap(8), s.Radius(17), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Role(ui.RoleStatus).Children(func() {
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
		return list[len(list)-1].key
	}, func(k, _ string) {
		if k != "" {
			seen.Set(k)
		}
	})
	label := func() string {
		list, k := turns.Get(), seen.Get()
		n := 0
		for i := len(list) - 1; i >= 0 && list[i].key != k; i-- {
			if list[i].key != liveKey {
				n++
			}
		}
		if n > 0 && n < len(list) {
			return itoa(n) + " new"
		}
		return "Latest"
	}
	ui.Show(func() bool { return !t.list.AtEnd() && len(turns.Get()) > 0 }, func() {
		row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(8), s.Justify(s.Center)).PassThrough(true).Children(func() {
			tap("Jump to the latest message", func() { a.toLatest(t) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(22), s.Padding(0, 18, 0, 14), s.Gap(6), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Children(func() {
				Icon("arrow-down", 16, tone.Text2)
				txt(label, font.Header, tone.Text).Style(s.FontFeatures("cv11, ss01, tnum"))
			})
		})
	})
}
