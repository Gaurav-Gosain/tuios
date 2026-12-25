package phone

import (
	"math"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
)

// cardLook is a look of the live card as the person chooses it.
type cardLook struct {
	look        livecard.Look
	name, words string
}

var cardLooks = []cardLook{
	{livecard.Automatic, "Automatic", "The card shows what fits: a question, one task, or all agents."},
	{livecard.Task, "One task", "One agent, with its step and its plan."},
	{livecard.List, "All agents", "One line for each agent."},
	{livecard.Tilly, "Tilly", "Tilly tells you what the agent says."},
}

func (a *App) cardLookName() string {
	a.on()
	set := a.Settings()
	if set.NoLiveCard || a.unasked(set) {
		return "Off"
	}
	for _, l := range cardLooks {
		if l.look == set.LiveCardLook {
			return l.name
		}
	}
	return cardLooks[0].name
}

func (a *App) liveCardPage() {
	inWords := a.Hooks.CardInWords
	c := ui.Current()
	work := setting(a, func(x Settings) bool { return !x.NoLiveCard && !a.unasked(x) }, func(x *Settings, v bool) { x.NoLiveCard = !v })
	ui.Watch(work.Get, func(now, was bool) {
		if now && !was {
			c.Post(a.askNotify)
		}
	})
	look := setting(a, func(x Settings) livecard.Look { return x.LiveCardLook }, func(x *Settings, v livecard.Look) { x.LiveCardLook = v })
	now := func() livecard.Look {
		for _, l := range cardLooks {
			if l.look == look.Get() {
				return l.look
			}
		}
		return livecard.Automatic
	}
	a.sub(fixed("Live card"), func() {
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingBottom(24)).Children(func() {
			column(cardStyle, s.MarginTop(16)).Children(func() {
				toggle("Agents at work", "One card shows the agents that you started or looked at, until their work ends. It is on the lock screen and at the top of the screen.", work)
			})
			lowered := func() bool {
				a.on()
				return work.Get() && a.Hooks.CardLowered != nil && a.Hooks.CardLowered()
			}
			ui.Show(lowered, func() {
				column(cardStyle, s.MarginTop(16), s.Padding(18), s.Gap(14)).Role(ui.RoleStatus).Children(func() {
					column(s.Gap(4)).Children(func() {
						txt("Live notifications are off for tuios", font.Name, tone.Text)
						txt("Android shows the card as an ordinary notification. Turn on live notifications in the settings of the device.", font.Line, tone.Text2)
					})
					button("Open the device settings", lookMain, a.Hooks.RaiseCard)
				})
			})
			ui.Show(work.Get, func() {
				section("Look", "")
				column(s.Gap(24)).Children(func() {
					for _, l := range cardLooks {
						cardChoice(l, inWords, func() bool { return now() == l.look }, func() { look.Set(l.look) })
					}
				})
			})
		})
	})
}

func cardChoice(l cardLook, inWords bool, on func() bool, choose func()) {
	tap(l.name+", "+l.words, choose).AccessSelected(on).Style(columnStyle, s.Gap(10), s.Radius(26), s.Background(s.Transparent)).Children(func() {
		row(s.Gap(12), s.PaddingX(4)).Children(func() {
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				txt(l.name, font.Name, tone.Text).Style(s.TextAlign(s.Start))
				txt(l.words, font.Line, tone.Text2).Style(s.TextAlign(s.Start))
			})
			column(s.Size(s.Px(24)), s.NoShrink(true)).Children(func() {
				ui.Show(on, func() { Icon("check", 22, tone.Accent) })
			})
		})
		ui.Box().Style(s.Padding(3), s.Radius(26), s.BorderWidth(2), s.BorderColor(func() s.Color {
			if on() {
				return tone.Text
			}
			return tone.Line2
		})).AccessHidden(true).Children(func() {
			if inWords {
				column(s.Radius(21), s.Background(tone.Raised), s.Padding(16), s.Gap(12)).Children(func() { cardNotice(cardSample(l.look)) })
				return
			}
			column(s.Radius(21), s.Background(tone.Raised), s.Padding(16), s.Height(160), s.Justify(s.SpaceBetween), s.Overflow(s.Clip)).Children(func() {
				cardPicture(cardSample(l.look))
			})
		})
	})
}

// cardSample is the card of the picture of a look. Automatic shows a question.
func cardSample(l livecard.Look) livecard.Card {
	const minute = 60 * 1000
	billing := livecard.Agent{Name: "billing-split", Where: "web on devbox", State: livecard.Works, Since: 12 * minute,
		Step: &livecard.Step{Kind: livecard.Edit, Word: "Edit", Text: "split.go"},
		Plan: &livecard.Plan{Done: 4, At: 5, Total: 7, Now: "write the tests"}, Changes: &livecard.Changes{Files: 6, Added: 128, Removed: 34},
		Say: "Rounding happens twice. I move it to one place and test old invoices."}
	switch l {
	case livecard.Automatic:
		billing.State = livecard.Needs
		billing.Ask = &livecard.Ask{Words: "Run this command?", Command: "git push origin billing-split", Shell: true, May: []string{livecard.Allow, livecard.Deny}}
		return livecard.Card{Look: livecard.Task, Title: "billing-split needs you", Side: "2 more at work", Agents: []livecard.Agent{billing}}
	case livecard.List:
		return livecard.Card{Look: l, Title: "3 agents at work", Side: "devbox, studio", Agents: []livecard.Agent{billing,
			{Name: "docs-site", State: livecard.Works, Step: &livecard.Step{Kind: livecard.Run, Word: "Run", Text: "make links"}},
			{Name: "flaky-login", State: livecard.Works, Step: &livecard.Step{Kind: livecard.Read, Word: "Read", Text: "session_test.go"}}}}
	}
	return livecard.Card{Look: l, Title: "billing-split is at work", Agents: []livecard.Agent{billing}}
}

var cardIcons = map[livecard.StepKind]string{livecard.Edit: "pencil", livecard.Run: "terminal", livecard.Read: "file-text", livecard.Search: "search", livecard.Think: "brain", livecard.Other: "bot"}

func pictureText(v string, size float32, weight int, c s.Color) ui.Element {
	return ui.Text(v).Style(s.Font(UIFont), s.FontSize(size), s.LineHeight(1.3), s.FontWeight(weight), s.TextColor(c), s.SingleLine(true))
}

func pictureIcon(name string, size float32, c s.Color) {
	ui.Icon(icon(name)).Style(s.Size(s.Px(size)), s.TextColor(c), s.NoShrink(true))
}

func fillRow() s.Attr { return s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0)) }

func cardPicture(c livecard.Card) {
	a := c.Agents[0]
	times := []string{"12:41", "4:07", "1:15"}
	diff := func() {
		pictureText("+"+itoa(a.Changes.Added), 13, 600, tone.Ok)
		pictureText("−"+itoa(a.Changes.Removed), 13, 600, tone.Err)
	}
	switch {
	case a.Ask != nil:
		row(s.Gap(12)).Children(func() {
			planRing(a.Plan, "", tone.Need)
			column(fillRow()).Children(func() {
				pictureText(a.Name+" asks", 17, 600, tone.Text)
				pictureText(a.Ask.Words, 13.5, 400, tone.Text2)
			})
			pictureText("0:38", 15, 400, tone.Need).Style(tabular, s.AlignSelf(s.Start), s.NoShrink(true))
		})
		row(s.Radius(9), s.Background(tone.Fill), s.Padding(6, 10), s.Gap(8)).Children(func() {
			for _, w := range []struct {
				text string
				c    s.Color
			}{{"$", tone.Text3}, {a.Ask.Command, tone.Text}} {
				ui.Text(w.text).Style(s.Font(MonoFont), s.FontSize(13), s.LineHeight(1.3), s.TextColor(w.c), s.SingleLine(true))
			}
		})
		row(s.Gap(8)).Children(func() {
			for _, b := range []struct {
				text   string
				bg, fg s.Color
			}{{"Reject", tone.Fill2, tone.Text}, {"Allow once", tone.PrimBg, tone.PrimFg}} {
				row(fillRow(), s.Height(34), s.Radius(17), s.Background(b.bg), s.Justify(s.Center)).Children(func() { pictureText(b.text, 14.5, 600, b.fg) })
			}
		})
	case c.Look == livecard.List:
		row(s.Gap(12)).Children(func() {
			pictureText(c.Title, 17, 600, tone.Text).Style(fillRow())
			pictureText(c.Side, 13.5, 400, tone.Text2).Style(s.NoShrink(true))
		})
		for i, x := range c.Agents {
			row(s.Gap(9)).Children(func() {
				row(s.Size(s.Px(24)), s.Radius(7), s.NoShrink(true), s.Justify(s.Center), s.Background(tone.Work.Alpha(0.15))).Children(func() { pictureIcon(cardIcons[x.Step.Kind], 14, tone.Work) })
				pictureText(x.Name, 14, 600, tone.Text).Style(s.NoShrink(true))
				pictureText(x.Step.Word+" "+x.Step.Text, 14, 400, tone.Text2).Style(fillRow())
				pictureText(times[i], 13, 400, tone.Text2).Style(tabular, s.NoShrink(true))
			})
		}
	case c.Look == livecard.Tilly:
		row(s.Gap(12), s.Align(s.Start)).Children(func() {
			row(s.Size(s.Px(58)), s.Radius(16), s.NoShrink(true), s.Justify(s.Center), s.Background(tone.Work.Alpha(0.13))).Children(func() {
				ui.Image(brand("tilly")).Style(s.Size(s.Px(46)))
				row(s.Position(s.Absolute), s.Right(-6), s.Bottom(-6), s.Size(s.Px(22)), s.Radius(11), s.Justify(s.Center), s.Background(tone.Work), s.BorderWidth(3), s.BorderColor(tone.Raised)).Children(func() {
					pictureIcon("pencil", 9, tone.PrimFg)
				})
			})
			column(fillRow(), s.Gap(2)).Children(func() {
				pictureText(a.Name+" on devbox", 13.5, 400, tone.Text2)
				pictureText(a.Say, 16.5, 600, tone.Text).Style(s.SingleLine(false), s.MaxLines(3))
			})
		})
		row(s.Gap(10)).Children(func() {
			row(s.Gap(5), s.Radius(8), s.Background(tone.Fill), s.Padding(3, 8)).Children(func() {
				pictureIcon("pencil", 12, tone.Work)
				pictureText(a.Step.Text, 13, 400, tone.Text)
			})
			diff()
			ui.Box().Style(fillRow())
			pictureText(times[0], 13, 400, tone.Text2).Style(tabular)
		})
	default:
		row(s.Gap(12)).Children(func() {
			planRing(a.Plan, cardIcons[a.Step.Kind], tone.Work)
			column(fillRow()).Children(func() {
				pictureText(a.Name, 17, 600, tone.Text)
				pictureText(a.Where, 13.5, 400, tone.Text2)
			})
			pictureText(times[0], 15, 400, tone.Text2).Style(tabular, s.AlignSelf(s.Start), s.NoShrink(true))
		})
		row(s.Gap(5)).Children(func() {
			pictureText(a.Step.Word, 16, 600, tone.Text)
			pictureText(a.Step.Text, 16, 400, tone.Text)
		})
		planBar(a.Plan)
		row(s.Gap(8)).Children(func() {
			pictureText("Step "+itoa(a.Plan.At)+" of "+itoa(a.Plan.Total)+", "+a.Plan.Now, 13, 400, tone.Text2).Style(fillRow())
			diff()
		})
	}
}

func planRing(p *livecard.Plan, sign string, c s.Color) {
	const size, line = 46, 4
	row(s.Size(s.Px(size)), s.NoShrink(true), s.Justify(s.Center)).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, float32(size-line)/2
		pt.StrokePath(new(ui.Path).Circle(cx, cy, rad), line, tone.Fill2)
		var arc ui.Path
		const parts = 48
		end := 2 * math.Pi * float64(p.Done) / float64(p.Total)
		for i := range parts + 1 {
			sin, cos := math.Sincos(end * float64(i) / parts)
			x, y := cx+rad*float32(sin), cy-rad*float32(cos)
			if i == 0 {
				arc.MoveTo(x, y)
			} else {
				arc.LineTo(x, y)
			}
		}
		pt.StrokePath(&arc, line, c)
	}).Children(func() {
		if sign == "" {
			pictureText("!", 22, 600, c)
			return
		}
		pictureIcon(sign, 18, c)
	})
}

// cardNotice is the card as Android draws it: a notification in the style of the
// system.
func cardNotice(c livecard.Card) {
	a := c.Agents[0]
	body, more := LiveCard{tail: a.Where}.words(c.Look, a), ""
	if a.Ask != nil {
		more = "\n" + c.Side
	}
	if c.Look == livecard.List {
		var lines []string
		for _, x := range c.Agents {
			lines = append(lines, x.Name+": "+x.Step.Word+" "+x.Step.Text)
		}
		body = strings.Join(lines, "\n")
	}
	bar := c.Look == livecard.Task && a.Ask == nil
	if lines := strings.SplitN(body, "\n", 3); bar && len(lines) == 3 {
		body = lines[0] + "\n" + lines[1]
	}
	row(s.Gap(12), s.Align(s.Start)).Children(func() {
		row(s.Size(s.Px(28)), s.Radius(14), s.NoShrink(true), s.Justify(s.Center), s.Background(tone.Work)).Children(func() { pictureIcon("terminal", 16, tone.PrimFg) })
		column(fillRow(), s.Gap(4)).Children(func() {
			if bar {
				pictureText("tuios, "+a.Where, 12, 400, tone.Text2)
			}
			row(s.Gap(8)).Children(func() {
				pictureText(c.Title, 15, 600, tone.Text).Style(fillRow())
				if a.Ask == nil && c.Look != livecard.List {
					pictureText("12:41", 13, 400, tone.Text2).Style(tabular, s.NoShrink(true))
				}
			})
			pictureText(body+more, 14, 400, tone.Text2).Style(s.SingleLine(false))
			if bar {
				column(s.PaddingTop(6)).Children(func() { planBar(a.Plan) })
			}
			row(s.Gap(24), s.PaddingTop(8)).Children(func() {
				if a.Ask != nil {
					pictureText("Reject", 14, 600, tone.Accent)
					pictureText("Allow once", 14, 600, tone.Accent)
				}
				pictureText("Hide", 14, 600, tone.Accent)
			})
		})
		if c.Look == livecard.Tilly {
			ui.Image(brand("tilly")).Style(s.Size(s.Px(44)), s.NoShrink(true))
		}
	})
}

func planBar(p *livecard.Plan) {
	row(s.Gap(4)).Children(func() {
		for i := range p.Total {
			c := tone.Fill2
			switch {
			case i < p.Done:
				c = tone.Work
			case i == p.At-1:
				c = tone.Work.Alpha(0.55)
			}
			ui.Box().Style(fillRow(), s.Height(6), s.Radius(3), s.Background(c))
		}
	})
}
