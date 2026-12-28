package phone

import (
	"hash/fnv"
	"strings"
	"time"
	"unicode/utf8"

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

// A long message of the person shows its first foldedLines lines. One that is a
// little longer shows whole: a fold must save more room than its button takes.
const (
	foldedLines = 12
	foldsFrom   = 16
)

// linesOf is about how many lines text takes in a box room wide.
func linesOf(text string, room, size float32) int {
	perLine := max(1, int(room/(size*0.5)))
	n := 0
	for l := range strings.Lines(text) {
		n += 1 + max(0, utf8.RuneCountInString(strings.TrimRight(l, "\n"))-1)/perLine
	}
	return n
}

func (a *App) promptBlock(t *talk, e appui.Entry) {
	const indent, inset = 48, 16
	column(s.Align(s.End), s.Gap(6), s.PaddingLeft(indent)).Children(func() {
		text := transcriptview.PersonText(e.Text)
		key := "words-" + e.ID
		open, size, win := a.isOpen(t, key), textSize(font.Body), ui.Current().Size()
		long := ui.NewMemo(func() bool {
			wide := win.Get().Width
			if t.list != nil && t.list.Size().Get().Width > 0 {
				wide = t.list.Size().Get().Width
			}
			return linesOf(text, min(wide, talkWidth)-2*margin-indent-2*inset, size()) >= foldsFrom
		})
		bubble := func(lines func() int) ui.Element {
			box := column(s.Align(s.Start), s.MaxWidth(s.Percent(100)), s.Padding(10, inset), s.Radius(20, 20, 6, 20), s.Background(tone.Fill2), s.Overflow(s.Clip))
			box.Children(func() {
				txt(text, font.Body, tone.Text).Style(s.MaxWidth(s.Percent(100)), s.MaxLines(lines))
				ui.Show(long.Get, func() {
					label := func() string {
						if open() {
							return "Show less"
						}
						return "Show all"
					}
					tap(label, func() { a.unfold(t, key) }).Style(s.MinHeight(touch), s.Margin(0, -inset, -10, -inset), s.PaddingX(inset), s.AlignSelf(s.Stretch), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
						txt(label, font.Section, tone.Text2)
					})
				})
			})
			return box
		}
		folded := func() int {
			if long.Get() && !open() {
				return foldedLines
			}
			return 0
		}
		a.holdText(bubble(folded), "your message", fixed(text), false, func() { bubble(func() int { return foldedLines }) })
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
	face := func() {
		row(s.MinHeight(48), s.Padding(0, 0, 0, 14)).Children(func() {
			txt(lang, font.Small, tone.Text3).Style(s.Grow(1), s.Basis(0)).Unselectable()
			tap("Copy the code", func() { a.copy(code()) }).Style(s.Size(s.Px(48)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("copy", 18, tone.Text2)
			})
		})
		withMark(b.Body(), MarkWide)
	}
	a.holdText(box, "the code", code, true, func() { column(s.Background(tone.Well)).Children(face) })
	box.Children(face)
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
	ui.Show(func() bool { return plan.Get().all > 0 }, func() {
		a.inColumn(func() {
			tap(func() string { p := plan.Get(); return "Plan, " + p.count() + ", " + p.words }, func() { t.plans.Set(true) }).
				Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Gap(9), s.PaddingTop(8), s.PaddingBottom(4)).Children(func() {
				row(s.Gap(10)).Children(func() {
					line(func() string { return plan.Get().words }, fontStep, tone.Text).Style(s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
					txt(func() string { return plan.Get().count() }, fontResult, tone.Text2).Style(s.NoShrink(true), tabular)
					Icon("chevron-down", 18, tone.Text3)
				})
				row(s.Height(2), s.Radius(1), s.Background(tone.Fill2), s.Overflow(s.Clip)).Children(func() {
					ui.Box().Style(s.Height(2), s.Radius(1), s.Background(tone.Text3), s.Width(func() s.Length {
						p := plan.Get()
						return s.Percent(100 * float32(p.at()) / float32(max(p.all, 1)))
					}))
				})
			})
		})
	})
}

func (a *App) planSheet(t *talk) {
	a.sheet(t.plans, "Plan", 0.86, func() {
		ui.DynamicOn(func() uint64 { a.on(); return t.plan().sig }, func(uint64) { planSteps(t.todos()) })
	})
}

func planSteps(todos []transcriptview.Todo) {
	column(s.Gap(12)).Children(func() {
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
