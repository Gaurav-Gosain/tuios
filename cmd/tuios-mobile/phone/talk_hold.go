package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// picked is a text of the conversation from which the person takes a part.
type picked struct {
	text string
	code bool
}

// holdText gives el, which shows text, the menu of a long press.
func (a *App) holdText(el ui.Element, name string, text func() string, code bool, face func()) {
	a.onHold(el, name, face, func() []act {
		words := text()
		return []act{
			{icon: "copy", name: "Copy", run: func() { a.copy(words) }},
			{icon: "quote", name: "Quote", run: func() { a.quoteHere(words) }},
			{icon: "text-select", name: "Select", run: func() {
				if t := a.talkHere(); t != nil {
					t.pick.Set(picked{words, code})
					t.picks.Set(true)
				}
			}},
		}
	})
}

// talkHere is the conversation that shows.
func (a *App) talkHere() *talk {
	r, _ := a.peekTop()
	return a.talks[r.key()]
}

// pickSheet shows a text whose parts the person can choose.
func (a *App) pickSheet(t *talk) {
	a.sheet(t.picks, "Select text", 0.86, func() {
		now := t.pick.Peek()
		box := column(s.Padding(14, 16), s.Radius(14), s.Background(tone.Well))
		box.Children(func() {
			if now.code {
				mono(now.text, fontStep, tone.Text).Selectable()
			} else {
				txt(now.text, font.Body, tone.Text).Selectable()
			}
		})
		row(s.Gap(10)).Children(func() {
			for _, x := range []struct {
				name string
				run  func(string)
			}{{"Copy", a.copy}, {"Quote", func(text string) { a.quote(t, text) }}} {
				button(x.name, lookPlain, func() {
					text := ui.Untrack(func() string { return selected(box) })
					if text == "" {
						text = strings.TrimSpace(now.text)
					}
					t.picks.Set(false)
					x.run(text)
				}).Style(s.Grow(1), s.Basis(0))
			}
		})
	})
}
