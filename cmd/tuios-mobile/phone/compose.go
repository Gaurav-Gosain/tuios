package phone

import (
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// compose is the message box with what waits over it. In place of it the page
// says why this device may not send. bars are nil on a page without them.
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

// shutKind is how an agent ended.
type shutKind int

const (
	shutNot shutKind = iota
	// shutProgram is an agent whose program ended, in a pane that stays.
	shutProgram
	// shutPane is an agent whose pane is gone.
	shutPane
)

// followClosed notes which agents of the open conversations ended. Only a new
// list of the machine can say so, or take it back.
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

// gone reports whether the pane at r is not on its machine any more.
func (a *App) gone(r Route) bool { return a.shutAt(r) == shutPane }

// closed reports whether no agent can get a message at r: its pane is gone, or
// its program ended.
func (a *App) closed(r Route) bool { return a.shutAt(r) != shutNot }

// closedNote stands in place of the message box when the agent is closed. The
// words that were in the box stay on the screen.
func (a *App) closedNote(r Route) {
	draft := a.draft(talkDraft + r.key())
	column(s.Gap(10), s.Padding(16, 18), s.Margin(8, 0, 0, 0), s.Radius(24), raisedStyle).Children(func() {
		txt("This agent is closed.", font.Name, tone.Text)
		ui.Show(func() bool { return strings.TrimSpace(draft.Get()) != "" }, func() {
			txt("Your message is not sent:", font.Line, tone.Text2)
			txt(draft.Get, font.Body, tone.Text).Style(s.MaxLines(6)).Selectable()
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
		return a.works(r) && a.isUp(r.Machine) && steers(a.rowAt(r).Agent)
	})
	x := a.attachedAt(r)
	hasText := ui.NewMemo(func() bool { return strings.TrimSpace(draft.Get()) != "" })
	some := func() bool { a.on(); return hasText.Get() || !x.empty() }
	ready := func() bool {
		return some() && x.busy == "" && !x.asksVoice && (len(x.pics) == 0 || !a.isUp(r.Machine) || x.checked && x.why == "")
	}
	send := func() {
		if !ui.Untrack(ready) || a.closed(r) {
			return
		}
		to := r
		to.Title = a.nameAt(r)
		if ag := a.rowAt(r).Agent; ag != nil {
			to.Harness = ag.Harness
		}
		m := message{Text: draft.Peek(), Files: x.files, Comments: x.comments, Draft: x.id}
		for _, p := range x.pics {
			m.Images = append(m.Images, p.data)
		}
		if _, err := a.send(to, m); err != nil {
			a.say(err.Error(), nil)
			return
		}
		a.change(func() { *x = attached{} })
		draft.Set("")
		a.keepDrafts()
		a.toLatest(t)
	}
	hint := func() string {
		a.on()
		if a.works(r) {
			return "Add a message"
		}
		return "Message " + a.nameAt(r)
	}
	stacked := func() bool { return a.scale() >= hugeText && t.page().Width < oneColumn }
	add := func() {
		if a.hasPlus() {
			roundIcon("plus", "Add pictures or files", func() { a.plus(a.plusOf(r)) }).Disabled(func() bool { a.on(); return x.busy != "" })
		}
	}
	a.attachedRows(t, x)
	column(s.NoShrink(true), s.Margin(8, -6, 0, -6), s.Radius(28), raisedStyle).Children(func() {
		ui.Show(func() bool { a.on(); return len(x.pics)+len(x.files) > 0 }, func() {
			ui.ScrollView().KeepFocus().Style(s.NoShrink(true), s.Padding(14, 16, 0, 16), s.MaxHeight(func() float32 { return max(boxFillLeast, t.page().Height*boxFill) })).Children(func() {
				a.pictureStrip(func() []picture { return x.pics }, func(id int) {
					a.setAttached(r, slices.DeleteFunc(slices.Clone(x.pics), func(p picture) bool { return p.id == id }), x.files, x.comments)
				})
				a.fileChips(func() []sentFile { return x.files }, func(f sentFile) func() { return a.opensFile(f, true) }, func(i int) {
					a.setAttached(r, x.pics, slices.Delete(slices.Clone(x.files), i, i+1), x.comments)
				})
			})
		})
		a.messageRow(t, x, draft, hint, stacked, add, works, some, ready, send)
	})
}

// hintFits guesses if the hint stays on one line beside the buttons of the box.
func (a *App) hintFits(hint string, page float32) bool {
	return page == 0 || float32(len([]rune(hint)))*8.6*a.scale() <= page-190
}

// sendRadius is the corner of Send and Stop, in step with the corner of the box.
const sendRadius = 21

func roundIcon(name, label string, fn func()) ui.Element {
	return tap(label, fn).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(name, 21, tone.Text2) })
}

func (a *App) messageRow(t *talk, x *attached, draft *ui.Signal[string], hint func() string, stacked func() bool, add func(), works *ui.Memo[bool], some, ready func() bool, send func()) {
	left := func() float32 {
		if a.hasPlus() && !stacked() {
			return 4
		}
		return 20
	}
	row(s.Align(s.End), s.Justify(s.End), s.Wrap(stacked), s.Gap(4), s.MinHeight(62), s.Padding(7), s.PaddingLeft(left)).Children(func() {
		ui.Show(func() bool { return !stacked() }, add)
		field := ui.TextAreaBase(draft).Placeholder(func() string {
			if !stacked() && (a.scale() >= largeText || !a.hintFits(hint(), t.page().Width)) {
				return "Message"
			}
			return hint()
		}).Autocorrect(true).Lines(1, 6).OnChange(a.keepDrafts)
		field.Label(hint).Style(s.Grow(1), s.Basis(func() s.Length {
			if stacked() {
				return s.Percent(100)
			}
			return s.Px(0)
		}), s.MinWidth(0), s.MaxHeight(func() s.Length { return s.Px(a.fieldHeight(t)) }), s.PaddingY(fieldPad), face(font.Body), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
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
		ui.Show(stacked, add)
		if a.Hooks.Dictate != nil {
			ui.Show(func() bool { return stacked() || a.wide() || !some() }, func() {
				roundIcon("mic", "Speak", func() { a.speakTo(t.r) }).Disabled(func() bool { a.on(); return x.busy != "" })
			})
		}
		ui.Show(works.Get, func() { a.stopButton(t, some) })
		ui.Show(func() bool { return some() || !works.Get() }, func() {
			on := func() bool { return ready() }
			tap("Send", send).Disabled(func() bool { return !on() }).DimDisabled(false).Style(s.Size(s.Px(48)), s.Radius(sendRadius), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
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

// fieldHeight is the most height of the text field: fewer lines on a short page.
func (a *App) fieldHeight(t *talk) float32 {
	lines := float32(3)
	switch a.roomOf(t) {
	case roomFull:
		return noLimit
	case roomLeast:
		if lines = 2; a.keyboardUp() {
			lines = 1
		}
	}
	return 2*fieldPad + lines*font.Body.Line*a.scale()
}

// stopButton stops the work. It loses its word when the person types, to make
// room for Send. Its sign shows without the word that the stop is on its way.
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
	tap(word, func() { a.stopWork(t.r) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.MinHeight(48), s.MinWidth(48), s.Radius(sendRadius), s.Gap(9), s.Background(tone.Fill2), s.PaddingX(func() float32 {
		if typed() {
			return 0
		}
		return 18
	})).Children(func() {
		ui.Show(func() bool { a.on(); return a.stopping(t.r) }, func() { breathes(13, tone.Text2).Style(s.NoShrink(true)) }, func() {
			ui.Box().Style(s.Size(s.Px(13)), s.Radius(3.5), s.NoShrink(true), s.Background(tone.Err))
		})
		ui.Show(func() bool { return !typed() }, func() { txt(word, font.Header, tone.Text) })
	})
}
