package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// compose is the message box with what waits over it. In place of it the page
// says why this device may not send.
func (a *App) compose(t *talk) {
	r := t.r
	safe := ui.Current().SafeArea()
	right := ui.NewMemo(func() string {
		a.on()
		if ag := a.rowAt(r).Agent; ag != nil {
			return messageRight(ag.Harness)
		}
		return messageRight(r.Harness)
	})
	column(s.NoShrink(true), s.PaddingBottom(func() float32 {
		if safe.Get().Bottom > 0 {
			return 8
		}
		return 14
	})).Children(func() {
		ui.Show(func() bool {
			a.on()
			return t.why == nil || !t.why.grant
		}, func() {
			a.inColumn(func() {
				ui.Show(func() bool { return !t.reading.Get() }, func() { a.waitingRows(t) })
				ui.DynamicOn(right.Get, func(right string) {
					a.lacks(r.Machine, right)
					ui.Show(func() bool {
						a.on()
						return len(a.grantOf(r.Machine, right).Missing) == 0
					}, func() { a.messageBox(t) })
				})
			})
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
	ready := func() bool { return strings.TrimSpace(draft.Get()) != "" }
	send := func() {
		if !ui.Untrack(ready) {
			return
		}
		to := r
		to.Title = a.nameAt(r)
		if ag := a.rowAt(r).Agent; ag != nil {
			to.Harness = ag.Harness
		}
		if _, err := a.send(to, message{Text: draft.Peek()}); err != nil {
			a.say(err.Error(), nil)
			return
		}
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
	stacked := func() bool { return a.scale() >= hugeText }
	row(s.Align(s.End), s.Justify(s.End), s.Wrap(stacked), s.Gap(4), s.MarginTop(8), s.MinHeight(56), s.Padding(4, 4, 4, 20), s.Radius(28), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Children(func() {
		field := ui.TextAreaBase(draft).Placeholder(hint).Autocorrect(true).Lines(1, 6).OnChange(a.keepDrafts)
		field.Label(hint).Style(s.Grow(1), s.Basis(func() s.Length {
			if stacked() {
				return s.Percent(100)
			}
			return s.Px(0)
		}), s.MinWidth(0), s.PaddingY(11), face(font.Body), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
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
		ui.Show(works.Get, func() { a.stopButton(t, ready) })
		ui.Show(func() bool { return ready() || !works.Get() }, func() {
			on := func() bool { return ready() }
			tap("Send", send).Disabled(func() bool { return !on() }).DimDisabled(false).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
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

// stopButton stops the work. It loses its word when the person types, to make
// room for Send.
func (a *App) stopButton(t *talk, typed func() bool) {
	word := func() string {
		a.on()
		if t.stopping != 0 && t.stopping == a.rowAt(t.r).Since {
			return "Stopping"
		}
		return "Stop"
	}
	tap(word, func() { a.stopTalk(t) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.MinHeight(48), s.MinWidth(48), s.Radius(24), s.Gap(9), s.Background(tone.Fill2), s.PaddingX(func() float32 {
		if typed() {
			return 0
		}
		return 18
	})).Children(func() {
		ui.Box().Style(s.Size(s.Px(13)), s.Radius(3.5), s.NoShrink(true), s.Background(tone.Err))
		ui.Show(func() bool { return !typed() }, func() { txt(word, font.Header, tone.Text) })
	})
}
