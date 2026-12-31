package phone

import (
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) compose(t *talk, bars *talkBars) {
	r := t.r
	safe := ui.Current().SafeArea()
	right := ui.NewMemo(func() string {
		a.on()
		if ag := a.rowAt(r).Agent; ag != nil {
			return messageRight(ag.Harness)
		}
		return messageRight(r.Harness)
	})
	column(s.Shrink(1), s.MinHeight(0), s.PaddingBottom(func() float32 {
		if safe.Get().Bottom > 0 {
			return a.footRoom(8)
		}
		return a.footRoom(14)
	})).Children(func() {
		ui.Show(func() bool {
			a.on()
			return t.why == nil || !t.why.grant
		}, func() {
			row(s.Justify(s.Center), s.Shrink(1), s.MinHeight(0), s.PaddingX(margin)).Children(func() {
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.MaxWidth(talkWidth)).Children(func() {
					rows := column()
					if bars != nil {
						rows = bars.leaves(bars.rows, 10)
					}
					rows.Children(func() { a.waitingRows(t) })
					x := a.attachedAt(r)
					a.followPictures(r, x)
					ui.DynamicOn(right.Get, func(right string) {
						a.lacks(r.Machine, right)
						ui.Show(func() bool {
							a.on()
							return len(a.lastGrantOf(r.Machine, right).Missing) == 0 && !a.closed(r)
						}, func() { a.messageBox(t) })
						ui.Show(func() bool { a.on(); return a.closed(r) }, func() { a.closedNote(r) })
					})
				})
			})
		})
	})
}

type shutKind int

const (
	shutNot shutKind = iota
	shutProgram
	shutPane
)

func (a *App) followClosed() {
	for _, t := range a.talks {
		m := a.machineOf(t.r.Machine)
		if t.r.Window == "" || m == nil || !m.Up() || !m.State.Fresh() {
			continue
		}
		switch {
		case a.rowAt(t.r).Agent != nil:
			t.shut = shutNot
		case m.State.Gone[t.r.Window]:
			t.shut = shutPane
		case m.State.Ended[t.r.Window]:
			t.shut = max(t.shut, shutProgram)
		}
	}
}

func (a *App) shutAt(r Route) shutKind {
	if t := a.talks[r.key()]; t != nil {
		return t.shut
	}
	return shutNot
}

func (a *App) gone(r Route) bool { return a.shutAt(r) == shutPane }

func (a *App) closed(r Route) bool { return a.shutAt(r) != shutNot }

func (a *App) closedNote(r Route) {
	draft := a.draft(talkDraft + r.key())
	column(s.Gap(12), s.Padding(16), s.MarginTop(8), s.Radius(20), raisedStyle).Children(func() {
		txt("This agent is closed.", font.Name, tone.Text)
		ui.Show(func() bool { return strings.TrimSpace(draft.Get()) != "" }, func() {
			column(s.Gap(4), s.Padding(12, 16), s.Radius(12), s.Background(tone.Well)).Children(func() {
				txt("Unsent message", font.Section, tone.Need)
				txt(draft.Get, font.Body, tone.Text).Style(s.MaxLines(6)).Selectable()
			})
			button("Copy the message", lookPlain, func() { a.copy(draft.Peek()) })
		})
		button("Open the project", lookPlain, func() {
			a.Open(Route{Kind: routeSession, Machine: r.Machine, Session: r.Session, Title: r.Session}, false)
		})
	})
}

func (a *App) messageBox(t *talk) {
	r := t.r
	draft := a.draft(talkDraft + r.key())
	works := ui.NewMemo(func() bool {
		a.on()
		return a.works(r) && steers(a.rowAt(r).Agent)
	})
	x := a.attachedAt(r)
	hasText := ui.NewMemo(func() bool { return strings.TrimSpace(draft.Get()) != "" })
	some := func() bool { a.on(); return hasText.Get() || !x.empty() }
	ready := func() bool {
		return some() && x.busy == "" && !x.asksVoice && (len(x.pics) == 0 || !a.isUp(r.Machine) || x.check != nil && x.check.ready && x.check.why == "")
	}
	confirm := ui.NewSignal(recipient{})
	submit := func(accepted recipient) {
		confirm.Set(recipient{})
		if !ui.Untrack(ready) || a.closed(r) {
			return
		}
		shown := a.shownRecipient(t)
		target, ok := a.draftTo[draft]
		if !ok {
			target = shown
			if x.id != "" {
				target = x.target
			}
		}
		live := !t.saved && a.isUp(r.Machine)
		now := recipient{r.Window, a.sawAgent(r)}
		if x.id != "" && target == now && shown == now && x.target.agent.AgentSessionID == "" {
			target = x.target
		}
		first := target
		first.agent.AgentSessionID = now.agent.AgentSessionID
		if live && (x.id == "" || target == x.target) && target.agent.Harness != "" && target.agent.AgentSessionID == "" &&
			now.agent.AgentSessionID != "" && first == now && (shown == target || shown == now) {
			if accepted == (recipient{}) {
				a.say("The app cannot confirm the recipient. Check the conversation before you reply.", nil)
				confirm.Set(now)
				return
			}
			if accepted != now {
				a.say("The recipient changed. Check the conversation before you reply.", nil)
				return
			}
			target = now
		} else if accepted != (recipient{}) || !target.matches(r.Window, shown.agent) ||
			r.Harness != "" && target.agent.Harness == "" || x.id != "" && target != x.target || live && target != now {
			a.say("The app cannot confirm the recipient. Check the conversation before you reply.", nil)
			return
		}
		to := r
		to.Title = a.nameAt(r)
		if ag := a.rowAt(r).Agent; ag != nil {
			to.Harness = ag.Harness
		}
		m := message{Text: draft.Peek(), Files: x.files, Comments: x.comments, Draft: x.id, Saved: t.saved, reply: &target}
		for _, p := range x.pics {
			m.Images = append(m.Images, p.data)
		}
		if _, err := a.send(to, m); err != nil {
			a.say(err.Error(), nil)
			return
		}
		a.change(func() { *x = attached{} })
		delete(a.draftTo, draft)
		draft.Set("")
		a.flushDrafts(draftSettle)
	}
	hint := func() string {
		a.on()
		if a.works(r) {
			return "Add a message"
		}
		return "Message " + a.nameAt(r)
	}
	stacked := ui.NewMemo(func() bool {
		width := t.page().Width
		if width >= oneColumn || width <= 0 {
			return false
		}
		scale := a.scale()
		if scale >= hugeText || width < 190+80*scale || a.narrowComposer(t) {
			return true
		}
		if a.roomOf(t) != roomFull {
			return false
		}
		return linesOf(draft.Get(), width-2*margin-3*48, font.Body.Size*scale) > 2
	})
	add := func() {
		if a.hasPlus() {
			roundIcon("plus", "Add pictures or files", func() { a.plus(a.plusOf(r)) }).Disabled(func() bool { a.on(); return x.busy != "" })
		}
	}
	a.attachedRows(t, x)
	column(s.NoShrink(true), s.MarginTop(8), s.Radius(24), raisedStyle).Children(func() {
		ui.Show(func() bool { return t.asking.Get() && some() }, func() {
			txt(func() string { a.on(); return "To " + a.nameAt(r) + " on " + r.Machine }, font.Small, tone.Accent).
				Style(s.MaxLines(2), s.SingleLine(func() bool { return !stacked.Get() || a.keyboardUp() }), s.Padding(12, 16, 0, 16), s.FontWeight(500))
		})
		ui.Show(func() bool { a.on(); return len(x.pics)+len(x.files) > 0 }, func() {
			ui.ScrollView().KeepFocus().Style(s.NoShrink(true), s.Gap(10), s.Padding(12, 12, 0, 12), s.MaxHeight(func() float32 { return max(boxFillLeast, t.page().Height*boxFill) })).Children(func() {
				a.pictureStrip(func() []picture { return x.pics }, 0, func(id int) {
					a.setAttached(r, slices.DeleteFunc(slices.Clone(x.pics), func(p picture) bool { return p.id == id }), x.files, x.comments)
				})
				a.fileChips(func() []sentFile { return x.files }, func(f sentFile) func() { return a.opensFile(f, true) }, func(i int) {
					a.setAttached(r, x.pics, slices.Delete(slices.Clone(x.files), i, i+1), x.comments)
				})
			})
		})
		ui.Show(func() bool { return confirm.Get().window != "" && some() }, func() {
			txt(func() string {
				return "Check the conversation ID for " + a.nameAt(r) + ". " + confirm.Get().agent.AgentSessionID
			}, font.Line, tone.Text2).Style(s.MaxLines(3))
			button("Confirm and send", lookPlain, func() { submit(confirm.Peek()) })
		})
		a.messageRow(t, x, draft, hint, stacked.Get, add, works, some, ready, func() { submit(recipient{}) })
	})
}

const sendRadius = 24

func roundIcon(name, label string, fn func()) ui.Element {
	return tap(label, fn).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(name, 21, tone.Text2) })
}

func (a *App) messageRow(t *talk, x *attached, draft *ui.Signal[string], hint func() string, stacked func() bool, add func(), works *ui.Memo[bool], some, ready func() bool, send func()) {
	left := func() float32 {
		if stacked() && !a.narrowComposer(t) {
			return 8
		}
		if a.hasPlus() {
			return 4
		}
		return 20
	}
	row(s.Align(s.End), s.Justify(s.End), s.Wrap(stacked), s.GapX(4), s.When(stacked, s.GapX(8)), s.MinHeight(64), s.Padding(8), s.PaddingLeft(left),
		s.When(func() bool { return a.narrowComposer(t) }, s.PaddingRight(4))).Children(func() {
		ui.Show(func() bool { return !stacked() }, add)
		field := ui.TextAreaBase(draft)
		bounds := field.Size()
		size := textSize(font.Body)
		placeholder := func() string {
			a.on()
			if !a.isUp(t.r.Machine) {
				return "Send when connected"
			}
			return hint()
		}
		need := ui.NewMemo(func() float32 {
			return ui.ShapeText(placeholder(), s.Of(s.Font(UIFont), s.FontSize(size())), 0).Width
		})
		field.Placeholder(func() string {
			width := bounds.Get().Width
			if stacked() {
				width -= 16
			}
			if width < need.Get()+2 {
				return "Message"
			}
			return placeholder()
		}).Autocorrect(true).Lines(1, 6).OnChange(func() {
			if strings.TrimSpace(draft.Peek()) == "" {
				delete(a.draftTo, draft)
			} else if _, ok := a.draftTo[draft]; !ok {
				a.draftTo[draft] = a.shownRecipient(t)
			}
			a.keepDrafts()
		})
		field.Label(hint).Style(s.Grow(1), s.Basis(func() s.Length {
			if stacked() {
				return s.Percent(100)
			}
			return s.Px(0)
		}), s.MinWidth(0), s.MaxHeight(func() s.Length { return s.Px(a.fieldHeight(t)) }), s.PaddingX(func() float32 {
			if stacked() {
				return 8
			}
			return 0
		}), s.PaddingY(fieldPad), face(font.Body), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
		field.Style(s.When(func() bool { return a.keyboardUp() && a.roomOf(t) == roomLeast }, s.Padding(0), s.BorderWidth(fieldPad), s.BorderColor(s.Transparent)))
		keepCaret(field)
		field.OnFocus(func(on bool) {
			a.writing.Set(on)
			if on {
				t.reading.Set(false)
			}
		})
		ui.OnCleanup(func() { a.writing.Set(false) })
		field.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEnter || k.Mods != ui.Cmd {
				return false
			}
			send()
			return true
		})
		ui.Watch(t.focus.Get, func(n, was int) {
			if n > was {
				field.Focus()
			}
		})
		ui.Show(stacked, func() { row(s.Grow(1)).Children(add) })
		if a.Hooks.Pick != nil {
			ui.Show(func() bool {
				width := t.page().Width
				if (a.wide() || a.Hooks.Speech != nil) && a.Hooks.Dictate != nil {
					width -= 52
				}
				fits := width >= 390 && a.scale() < largeText
				if stacked() {
					fits = t.page().Width >= 360
				}
				return fits && some() && len(x.pics) == 0
			}, func() {
				roundIcon("image", "Add photos", func() {
					if x.busy == "" {
						a.addPhotos(a.plusOf(t.r))
					}
				}).KeepFocus().Disabled(func() bool { a.on(); return x.busy != "" })
			})
		}
		if a.Hooks.Dictate != nil {
			ui.Show(func() bool { return a.Hooks.Speech != nil || stacked() || a.wide() || !some() }, func() {
				a.mic(t, x)
			})
		}
		ui.Show(works.Get, func() { a.stopButton(t, some) })
		ui.Show(func() bool { return some() || !works.Get() }, func() {
			on := func() bool { return ready() }
			to := func() string { a.on(); return "To " + a.nameAt(t.r) + " on " + t.r.Machine }
			gap := func() float32 {
				if works.Get() && !stacked() {
					return 4
				}
				return 0
			}
			tap("Send", send).Description(to).Disabled(func() bool { return !on() }).DimDisabled(false).Style(s.MarginLeft(gap), s.Size(s.Px(48)), s.Radius(sendRadius), ui.Animate(colorMove), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
				if on() {
					return tone.PrimBg
				}
				return tone.Fill
			}), s.Disabled(s.Opacity(1))).Children(func() {
				ui.Icon(icon("arrow-up")).Style(s.Size(s.Px(20)), s.TextColor(func() s.Color {
					if on() {
						return tone.PrimFg
					}
					return tone.Text3
				}))
			})
		})
	})
}

const fieldPad = 11.5

func (a *App) narrowComposer(t *talk) bool {
	return a.wide() && t.page().Width < 360
}

func (a *App) fieldHeight(t *talk) float32 {
	lines := float32(3)
	switch a.roomOf(t) {
	case roomFull:
		return noLimit
	case roomShort:
		if a.narrowComposer(t) {
			lines = 2
		}
	case roomLeast:
		if lines = 2; a.keyboardUp() {
			lines = 1
		}
	}
	return 2*fieldPad + lines*font.Body.Line*a.scale()
}

func (a *App) stopButton(t *talk, writes func() bool) {
	typed := func() bool {
		return writes() || (a.hasPlus() || a.Hooks.Dictate != nil) && fewLetters(t.page().Width, a.scale())
	}
	word := func() string {
		a.on()
		if a.stopping(t.r) {
			return "Stopping"
		}
		return "Stop"
	}
	offline := func() bool { a.on(); return !a.isUp(t.r.Machine) }
	tap(word, func() { a.stopWork(t.r) }).Disabled(offline).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.MinHeight(48), s.MinWidth(48), s.Radius(16), s.Gap(8), s.Background(tone.Fill), s.PaddingX(func() float32 {
		if typed() {
			return 0
		}
		return 16
	})).Children(func() {
		ui.Show(func() bool { a.on(); return a.stopping(t.r) }, func() { breathes(13, tone.Text2).Style(s.NoShrink(true)) }, func() {
			ui.Box().Style(s.Size(s.Px(13)), s.Radius(3.5), s.NoShrink(true), s.Background(tone.Err))
		})
		ui.Show(func() bool { return !typed() }, func() { txt(word, font.Header, tone.Text) })
	})
}
