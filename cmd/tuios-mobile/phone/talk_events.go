package phone

import (
	"cmp"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// compactRow is where the harness made the first part of a conversation
// shorter. The summary that the agent keeps shows on a touch.
func (a *App) compactRow(t *talk, key string, e appui.Entry) {
	head, rest, _ := strings.Cut(transcriptview.EventWords(&e), "\n")
	rest = strings.TrimSpace(rest)
	open := a.isOpen(t, key)
	words := func() { txt(head, font.Small, tone.Text3).Style(s.TextAlign(s.Center), tabular) }
	if rest == "" {
		words()
		return
	}
	tap(head, func() { a.unfold(t, key) }).Expanded(open).Style(s.Align(s.Center), s.Justify(s.Center), s.MinHeight(touch), s.Radius(12)).Children(words)
	ui.Show(open, func() {
		column(s.Padding(14, 16), s.Radius(14), s.Background(tone.Well)).Children(func() { a.prose(rest) })
	})
}

// asideRow is what came in the person's place: one line, and a touch shows the
// rest.
func (a *App) asideRow(t *talk, key string, e appui.Entry) {
	open := a.isOpen(t, key)
	n := e.Note()
	icon := map[string]string{transcriptview.ByMail: "mail", transcriptview.ByOutput: "terminal"}[e.WrittenBy()]
	tap(n.Head, func() { a.unfold(t, key) }).Expanded(open).Style(foldStyle).Children(func() {
		signBox(func() { Icon(cmp.Or(icon, "bell"), 18, tone.Text3) })
		a.stepWords(func() {
			line(n.Head, fontStep, tone.Text2).Style(s.TextAlign(s.Start), s.Grow(1), s.Basis(0), s.MinWidth(0))
		}, func() {
			if e.At > 0 {
				txt(func() string {
					a.clock.Get()
					return clockOf(a.now(), e.At)
				}, fontResult, tone.Text3).Style(s.NoShrink(true), tabular)
			}
		}, func() {})
	})
	ui.Show(open, func() {
		panel(func() {
			column(s.Padding(14, 16), s.Gap(8)).Children(func() {
				txt(n.Body, font.Line, tone.Text2).Selectable()
				if e.Truncated {
					txt("The rest is in the terminal.", font.Small, tone.Text3)
				}
			})
		})
	})
}

// pastError is an error of the service that the agent got over.
func (a *App) pastError(t *talk, key string, e appui.Entry) {
	open := a.isOpen(t, key)
	head := oneLine(e.Text, 160)
	next := ""
	if e.Event != nil {
		next = oneLine(e.Event.Next, 60)
	}
	tap("Service error, "+head, func() { a.unfold(t, key) }).Expanded(open).Style(foldStyle, s.Align(s.Start), s.PaddingY(11)).Children(func() {
		signBox(func() { Icon("refresh-cw", 20, tone.Text3) })
		a.stepWords(func() {
			line(head, fontStep, tone.Text2).Style(s.TextAlign(s.Start), s.Grow(1), s.Basis(0), s.MinWidth(0))
		}, func() {
			if next != "" {
				line(next, fontResult, tone.Text3).Style(s.MaxWidth(s.Percent(60)))
			}
		}, func() {})
	})
	ui.Show(open, func() {
		panel(func() {
			txt(transcriptview.EventWords(&e), font.Line, tone.Text2).Selectable().Style(s.Padding(14, 16))
		})
	})
}

// limitRow says that the agent came to the limit of its plan, and when it can go
// on.
func (a *App) limitRow(t *talk, e appui.Entry) {
	column(raisedStyle, s.Radius(24), s.Padding(20), s.MarginX(-6), s.Gap(6)).Children(func() {
		row(s.Gap(10)).Children(func() {
			Icon("gauge", 20, tone.Err)
			txt("Stopped", font.Section, tone.Err)
		})
		name := harnessName(t.r.Harness)
		if name == "" {
			name = "The agent"
		} else {
			name = strings.ToUpper(name[:1]) + name[1:]
		}
		txt(name+" reached its limit", font.Card, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.3))
		if ev := e.Event; ev != nil && ev.ResumeAt > 0 {
			txt(func() string {
				a.clock.Get()
				if left := time.UnixMilli(ev.ResumeAt).Sub(a.now()); left > 0 {
					words := "It can go on at " + clockOf(a.now(), ev.ResumeAt)
					if d := transcriptview.Duration(a.now().UnixMilli(), ev.ResumeAt); d != "" {
						words += ", in " + d
					}
					return words + "."
				}
				return "It can go on now. Send a message to continue."
			}, font.Line, tone.Text2).Style(tabular)
		} else {
			txt(e.Text, font.Line, tone.Text2)
		}
		ui.Show(a.canStart, func() {
			row(s.PaddingTop(10)).Children(func() {
				button("Use another agent", lookPlain, func() { a.newOpen.Set(true) }).Style(s.Grow(1))
			})
		})
	})
}

// askedWell shows what the agent asked, and what the person chose.
func askedWell(st *appui.Step) {
	column(s.Padding(14, 16), s.Gap(14)).Children(func() {
		for _, q := range st.Questions {
			column(s.Gap(8)).Children(func() {
				txt(q.Question, font.Line, tone.Text).Style(s.FontWeight(500))
				known := false
				for _, o := range q.Options {
					chosen := o == q.Answer
					known = known || chosen
					answerLine(o, chosen)
				}
				if q.Answer != "" && !known {
					answerLine(q.Answer, true)
				}
			})
		}
	})
}

func answerLine(text string, chosen bool) {
	clr := tone.Text3
	if chosen {
		clr = tone.Text
	}
	row(s.Gap(10), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Width(18), s.MinHeight(font.Line.Line), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if chosen {
				Icon("check", 16, tone.Text)
			}
		})
		txt(text, font.Line, clr).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
	})
}
