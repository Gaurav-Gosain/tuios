package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) lockCards(on func() bool) {
	show := setting(a, func(x Settings) int { return int(x.Lock.Show) }, func(x *Settings, v int) { x.Lock.Show = LockShow(v) })
	allow := setting(a, func(x Settings) bool { return x.Lock.Allow }, func(x *Settings, v bool) { x.Lock.Allow = v })
	ui.Show(on, func() {
		name, words := "On the lock screen", "What it shows"
		if a.Hooks.OneForm {
			name, words = "In messages", "What they show"
		}
		section(name, "")
		card(func() {
			lockOptions(words, show)
			txt(func() string {
				if a.Hooks.OneForm {
					return oneFormWords(LockShow(show.Get()))
				}
				switch LockShow(show.Get()) {
				case LockFull:
					return "The lock screen shows the question and its answers."
				case LockNothing:
					return "Questions show after you unlock this device."
				}
				return "The lock screen shows which agent asks, and what kind of question it is. You can reject a request there."
			}, font.Line, tone.Text2).Style(s.Padding(0, 18, 16, 18))
			ui.Show(func() bool { return LockShow(show.Get()) == LockFull }, func() {
				hairline(18)
				toggle("Answer without an unlock", "One touch on a locked screen allows a request. Each person who holds this device can then do that.", allow)
			})
		})
	})
	if !a.Hooks.LiveCard {
		return
	}
	section("While you do something else", "")
	column(cardStyle, s.MarginBottom(24)).Children(func() {
		item{Icon: "bot", Name: fixed("Live card"), Value: a.cardLookName, First: true, Tap: a.goTo(routeLiveCard, "Live card")}.show()
	})
}

func lockOptions(label string, show *ui.Signal[int]) {
	column(s.Padding(16), s.Gap(12)).Children(func() {
		txt(label, font.Name, tone.Text)
		parts := ui.SegmentedBase(show)
		parts.Group.Label(label).Style(columnStyle, s.Padding(4), s.Radius(16), s.Background(tone.Fill)).Children(func() {
			for i, name := range []string{"Who asks", "Everything", "Nothing"} {
				on := func() bool { return show.Get() == i }
				parts.Segment().Label(name).Style(s.Direction(s.Horizontal), s.MinHeight(48), s.Padding(8, 12), s.Gap(12), s.Align(s.Center), s.Radius(12), pressStyle, s.Background(func() s.Color {
					if on() {
						return tone.Sel
					}
					return s.Transparent
				})).Children(func() {
					txt(name, font.Body, tone.Text).Style(s.Grow(1), s.Basis(0), s.FontWeight(500))
					ui.Box().Style(s.Width(20), s.NoShrink(true)).Children(func() {
						ui.Show(on, func() { Icon("check", 20, tone.Accent) })
					})
				})
			}
		})
	})
}

func oneFormWords(show LockShow) string {
	switch show {
	case LockFull:
		return "A message shows the question and its answers, also on the lock screen."
	case LockNothing:
		return "The app sends no message about a question. Open the app to see it."
	}
	return "A message shows which agent asks, and what kind of question it is. Open it to read the question and to answer."
}
