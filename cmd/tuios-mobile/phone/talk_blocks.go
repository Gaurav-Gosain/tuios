package phone

import (
	"hash/fnv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func (a *App) isOpen(t *talk, key string) func() bool {
	return func() bool {
		a.on()
		return t.open[key]
	}
}

func (a *App) unfold(t *talk, key string) {
	if t.list != nil {
		t.list.HoldPlace()
	}
	a.change(func() { t.open[key] = !t.open[key] })
}

func (a *App) promptBlock(e appui.Entry) {
	column(s.Align(s.End), s.Gap(6), s.PaddingLeft(48)).Children(func() {
		text := strings.TrimSpace(e.Text)
		bubble := func() ui.Element {
			box := ui.Box().Style(s.Padding(10, 16), s.Radius(20, 20, 6, 20), s.Background(tone.Fill2))
			box.Children(func() { txt(text, font.Body, tone.Text) })
			return box
		}
		a.holdText(bubble(), "your message", fixed(text), false, func() { bubble() })
		if e.At > 0 {
			txt(func() string {
				a.clock.Get()
				return clockOf(a.now(), e.At)
			}, font.Small, tone.Text3)
		}
	})
}

func clockOf(now time.Time, ms int64) string {
	t := time.UnixMilli(ms).In(now.Location())
	if y, m, d := now.Date(); t.Year() == y && t.Month() == m && t.Day() == d {
		return t.Format("15:04")
	}
	if now.Sub(t) < 6*24*time.Hour {
		return t.Format("Mon 15:04")
	}
	return t.Format("2 Jan 15:04")
}

func (a *App) prose(text string) *markdown.ViewElement {
	if size := ui.Untrack(textSize(font.Body)); a.markdown == nil || a.markdown.Theme.FontSize != size {
		small := markdown.HeadingStyle{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4}
		a.markdown = &markdown.Options{
			Theme: &markdown.Theme{
				FontSize: size, Font: UIFont, CodeFont: MonoFont, LineHeight: font.Body.Line / font.Body.Size, CodeLineHeight: 1.45,
				Text: tone.Text, Muted: tone.Text2, Link: tone.Accent, Strong: tone.Text,
				Code: tone.Text, CodeBackground: tone.Fill2, CodeSize: 0.78, InlineCodeSize: 0.875, InlineCodePadding: 0.3,
				BlockSpacing: 0.75, ItemSpacing: 0.375, ListIndent: 1.5,
				Headings: [6]markdown.HeadingStyle{
					{Size: 1.295, Weight: 600, Top: 0.8, Bottom: 0.35}, small, small, small, small, small,
				},
				QuoteBar: tone.Line2, QuoteText: tone.Text2, Rule: tone.Line2,
				CodeBlockBackground: tone.Well, CodeBlockRadius: 14,
				TableCellPadding: [2]float32{0.45, 0.4}, TableBorder: s.Transparent, TableHeader: s.Transparent, Checkbox: tone.Accent,
			},
			CodeBlock: a.codeBlock,
			Menu: func(m *ui.Menu, selection string) {
				if selection != "" {
					m.Item("Quote").OnClick(func() { a.quoteHere(selection) })
				}
			},
		}
	}
	return markdown.View(text, a.markdown)
}

func (a *App) codeBlock(b *markdown.CodeBlockView) {
	lang := b.Language
	if lang == "" {
		lang = "Code"
	}
	code := func() string { return strings.TrimSuffix(ui.Untrack(b.Code), "\n") }
	box := column(s.Radius(14), s.Background(tone.Well), s.Overflow(s.Clip))
	a.holdText(box, "the code", code, true, func() {
		mono(code(), fontStep, tone.Text).Style(s.Padding(14))
	})
	box.Children(func() {
		row(s.MinHeight(48), s.Padding(0, 0, 0, 14)).Children(func() {
			txt(lang, font.Small, tone.Text3).Style(s.Grow(1), s.Basis(0)).Unselectable()
			tap("Copy the code", func() { a.copy(code()) }).Style(s.Size(s.Px(48)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("copy", 18, tone.Text2)
			})
		})
		b.Body()
	})
}

// planNow is the list of steps that the agent gave itself.
type planNow struct {
	done, all, now int
	words          string
	sig            uint64
}

func (t *talk) todos() []transcriptview.Todo {
	blocks := t.conv.Blocks()
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].Kind == appui.BlockTodos {
			return blocks[i].Entry.Todos
		}
	}
	return nil
}

func (t *talk) plan() planNow { return planOf(t.todos()) }

func planOf(todos []transcriptview.Todo) planNow {
	p := planNow{all: len(todos), now: -1}
	h := fnv.New64a()
	next := ""
	for i, td := range todos {
		_, _ = h.Write([]byte(td.Status + "\x00" + td.Text + "\x00"))
		switch {
		case td.Status == "completed":
			p.done++
		case td.Status == "in_progress" && p.now < 0:
			p.now, p.words = i, td.Text
		case next == "":
			next = td.Text
		}
	}
	if p.words == "" {
		p.words = next
	}
	if p.done == p.all {
		p.words = "All steps are done"
	}
	p.sig = h.Sum64()
	return p
}

// at is the step that the agent is at, or how many are done.
func (p planNow) at() int {
	if p.now >= 0 {
		return p.now + 1
	}
	return p.done
}

func (p planNow) count() string { return itoa(p.at()) + " of " + itoa(p.all) }

// planLine is the plan of the agent in one line over the conversation: a touch
// shows all its steps.
func (a *App) planLine(t *talk) {
	plan := ui.NewMemo(func() planNow {
		a.on()
		return t.plan()
	})
	const key = "plan"
	open := a.isOpen(t, key)
	ui.Show(func() bool { return plan.Get().all > 0 }, func() {
		a.inColumn(func() {
			tap(func() string { p := plan.Get(); return "Plan, " + p.count() + ", " + p.words }, func() { a.change(func() { t.open[key] = !t.open[key] }) }).Expanded(open).
				Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Gap(9), s.PaddingTop(8), s.PaddingBottom(8)).Children(func() {
				row(s.Gap(10)).Children(func() {
					line(func() string { return plan.Get().words }, fontStep, tone.Text).Style(s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
					txt(func() string { return plan.Get().count() }, fontResult, tone.Text2).Style(s.NoShrink(true), tabular)
					ui.Show(open, func() { Icon("chevron-up", 18, tone.Text3) }, func() { Icon("chevron-down", 18, tone.Text3) })
				})
				row(s.Height(2), s.Radius(1), s.Background(tone.Fill2), s.Overflow(s.Clip)).Children(func() {
					ui.Box().Style(s.Height(2), s.Radius(1), s.Background(tone.Text3), s.Width(func() s.Length {
						p := plan.Get()
						return s.Percent(100 * float32(p.at()) / float32(max(p.all, 1)))
					}))
				})
			})
			ui.Show(open, func() {
				ui.ScrollView().Style(s.MaxHeight(260), columnStyle, s.MarginBottom(8), s.Radius(14), s.Background(tone.Well)).Children(func() {
					ui.DynamicOn(func() uint64 { return plan.Get().sig }, func(uint64) { planSteps(t.todos()) })
				})
			})
		})
	})
}

func planSteps(todos []transcriptview.Todo) {
	column(s.Padding(14, 16), s.Gap(10)).Children(func() {
		for _, td := range todos {
			row(s.Gap(10), s.Align(s.Start)).Children(func() {
				clr := tone.Text
				ui.Box().Style(s.Width(18), s.MinHeight(21), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					switch td.Status {
					case "completed":
						clr = tone.Text3
						Icon("check", 16, tone.Text3)
					case "in_progress":
						ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(tone.Work))
					default:
						clr = tone.Text2
						ui.Box().Style(s.Size(s.Px(10)), s.Radius(5), s.BorderWidth(1.5), s.BorderColor(tone.Text3))
					}
				})
				txt(td.Text, font.Line, clr).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		}
	})
}
