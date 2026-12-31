package phone

import (
	"hash/fnv"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown/parser"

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

const (
	foldedLines = 12
	foldsFrom   = 16
)

func linesOf(text string, room, size float32) int {
	perLine := max(1, int(room/(size*0.5)))
	n := 0
	for l := range strings.Lines(text) {
		n += 1 + max(0, utf8.RuneCountInString(strings.TrimRight(l, "\n"))-1)/perLine
	}
	return n
}

func (a *App) promptBlock(t *talk, e appui.Entry) {
	const indent, inset = 20, 12
	column(s.Align(s.End), s.Gap(4), s.PaddingLeft(indent)).Children(func() {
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
			box := column(s.Align(s.Start), s.MaxWidth(s.Percent(100)), s.Padding(12, inset), s.Radius(20, 20, 8, 20), s.Background(tone.Work.Alpha(0.13)), s.Overflow(s.Clip))
			box.Children(func() {
				txt(text, font.Body, tone.Text).Style(s.MaxWidth(s.Percent(100)), s.MaxLines(lines))
				ui.Show(long.Get, func() {
					label := func() string {
						if open() {
							return "Show less"
						}
						return "Show all"
					}
					tap(label, func() { a.unfold(t, key) }).Style(s.MinHeight(touch), s.Margin(0, -inset, -12, -inset), s.PaddingX(inset), s.AlignSelf(s.Stretch), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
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
			}, font.Small, tone.Text3).Style(tabular, s.PaddingRight(4))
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
				FontSize: size, Font: UIFont, CodeFont: MonoFont, LineHeight: font.Body.Line / font.Body.Size, CodeLineHeight: 1.5,
				Text: tone.Text, Muted: tone.Text2, Link: tone.Accent, Strong: tone.Text,
				Code: tone.Text, CodeBackground: tone.Fill2, CodeColors: codeColors, CodeSize: font.Command.Size / font.Body.Size, InlineCodeSize: 0.875, InlineCodePadding: 0.3,
				BlockSpacing: 0.75, ItemSpacing: 0.375, ListIndent: 1.5,
				Headings: [6]markdown.HeadingStyle{
					{Size: 1.295, Weight: 600, Top: 0.8, Bottom: 0.35}, small, small, small, small, small,
				},
				QuoteBar: tone.Line2, QuoteText: tone.Text2, Rule: tone.Line2,
				CodeBlockBackground: tone.Well, CodeBlockRadius: cardRound,
				TableCellPadding: [2]float32{0.43, 0.5}, TableBorder: tone.Line, TableHeader: tone.Fill, Checkbox: tone.Accent,
			},
			CodeBlock: a.codeBlock,
			Menu: func(m *ui.Menu, selection string) {
				if selection != "" {
					m.Item("Quote").OnClick(func() { a.quoteHere(selection) })
				}
			},
		}
	}
	source, languages := plainFences(text)
	if len(languages) > 0 || strings.Contains(text, "|") {
		opts := &markdown.Options{Theme: a.markdown.Theme, CodeBlock: a.markdown.CodeBlock, Menu: a.markdown.Menu}
		if len(languages) > 0 {
			opts.CodeBlock = func(b *markdown.CodeBlockView) { a.showCode(b, languages[b.SourceLine()]) }
		}
		if strings.Contains(text, "|") {
			opts.Block = tableGuide
		}
		return markdown.View(source, opts)
	}
	return markdown.View(text, a.markdown)
}

func tableGuide(d *parser.Document, i int) bool {
	table := d.Block(i)
	if table.Kind != parser.Table || len(table.Align) < 2 {
		return false
	}
	widths := make([]float32, len(table.Align))
	simple := len(widths) >= 12 && table.Next-i >= 180
	var rows [][]string
	size := ui.Untrack(textSize(font.Body))
	for j := i + 1; j < table.Next; j = d.Block(j).Next {
		weight := font.Body.Weight
		if d.Block(j).Header {
			weight = 600
		}
		look := s.Of(s.Font(UIFont), s.FontSize(size), s.FontWeight(weight))
		var cells []string
		for k := j + 1; k < d.Block(j).Next && k-j-1 < len(widths); k++ {
			in := d.Inlines(k)
			cell := parser.PlainText(in)
			if simple {
				simple = len(in) == 0 || len(in) == 1 && in[0].Kind == parser.Text
				cells = append(cells, cell)
			}
			widths[k-j-1] = max(widths[k-j-1], min(24*size, ui.ShapeText(cell, look, 0).Width))
			simple = simple && widths[k-j-1] < 24*size
		}
		if simple {
			rows = append(rows, cells)
		}
	}
	total := float32(2)
	for _, w := range widths {
		total += w + 0.86*size + 1
	}
	guide := row(s.Order(1), s.AlignSelf(s.Stretch), s.Justify(s.End))
	box := guide.Size()
	guide.Children(func() {
		ui.Show(func() bool { return box.Get().Width > 0 && box.Get().Width < total }, func() {
			row(s.PaddingTop(8), s.Gap(8)).Children(func() {
				Icon("arrow-left", 16, tone.Text3)
				txt(plural(len(widths), "column", "columns"), font.Small, tone.Text2).Style(tabular)
				Icon("arrow-right", 16, tone.Text3)
			})
		})
	})
	if simple {
		wideTable(rows, widths, table.Align, size)
	}
	return simple
}

func wideTable(rows [][]string, widths []float32, align []parser.Align, size float32) {
	height := size*(1+font.Body.Line/font.Body.Size) + 1
	column(s.Overflow(s.ScrollX), s.Align(s.Start)).Children(func() {
		row(s.Align(s.Start), s.Background(tone.Line), s.Gap(1), s.Padding(1), s.Radius(size*.3), s.Overflow(s.Clip)).Role(ui.RoleTable).Children(func() {
			for i, w := range widths {
				col := column(s.NoShrink(true), s.Width(w+.86*size+2), s.Height(height*float32(len(rows))-1), s.Gap(1))
				show := col.InView(ui.InViewOptions{Margin: s.Edges{Left: 100, Right: 100}})
				col.Children(func() {
					ui.Show(show.Get, func() {
						for j, cells := range rows {
							text := ""
							if i < len(cells) {
								text = cells[i]
							}
							el := txt(text, font.Body, tone.Text).Role(ui.RoleCell).Style(s.Height(height-1), s.NoWrap(true), s.Background(tone.Raised), s.Padding(size*.5, size*.43))
							if j == 0 {
								el.Role(ui.RoleColumnHeader).Style(s.FontWeight(600), s.Background(tone.Fill))
							}
							switch align[i] {
							case parser.AlignRight:
								el.Style(s.TextAlign(s.End))
							case parser.AlignCenter:
								el.Style(s.TextAlign(s.Center))
							}
						}
					})
				})
			}
		})
	})
}

func (a *App) codeBlock(b *markdown.CodeBlockView) {
	a.showCode(b, "")
}

func (a *App) showCode(b *markdown.CodeBlockView, language string) {
	lang := language
	if lang == "" {
		lang = b.Language
	}
	if lang == "" {
		lang = "Code"
	}
	code := func() string { return strings.TrimSuffix(ui.Untrack(b.Code), "\n") }
	box := column(s.Radius(cardRound), s.Background(tone.Well), s.Overflow(s.Clip))
	face := func() {
		row(s.MinHeight(48), s.PaddingLeft(16), s.Background(tone.Fill)).Children(func() {
			txt(lang, font.Section, tone.Text2).Style(s.Grow(1), s.Basis(0)).Unselectable()
			tap("Copy the code", func() { a.copy(code()) }).Style(s.Size(s.Px(48)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("copy", 20, tone.Text2)
			})
		})
		if language == "" {
			withMark(b.Body(), MarkWide)
		} else {
			coloredCode(language, code()).Selectable()
		}
	}
	a.holdText(box, "the code", code, true, func() { column(s.Background(tone.Well)).Children(face) })
	box.Children(face)
}

type planNow struct {
	done, all, now int
	complete       [12]bool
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
			if i < len(p.complete) {
				p.complete[i] = true
			}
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

func (p planNow) at() int {
	if p.now >= 0 {
		return p.now + 1
	}
	return p.done
}

func (p planNow) count() string { return itoa(p.at()) + " of " + itoa(p.all) }

func (p planNow) draw(ink *ui.Painter, area ui.Rect) {
	if p.all == 0 {
		return
	}
	bar := ui.Rect{X: area.X, Y: area.Y + 2, W: area.W, H: 4}
	if p.all > len(p.complete) || area.W < float32(p.all*16) {
		ink.Fill(bar, tone.Fill2, 2)
		bar.W *= float32(p.done) / float32(p.all)
		if bar.W > 0 {
			ink.Fill(bar, tone.Work, 2)
		}
		return
	}
	step := (area.W + 4) / float32(p.all)
	bar.W = step - 4
	for i := range p.all {
		bar.X = area.X + float32(i)*step
		switch {
		case i == p.now:
			ink.Border(ui.Rect{X: bar.X, Y: area.Y, W: bar.W, H: 8}, tone.Work, 1, 4)
			ink.Fill(ui.Rect{X: bar.X + bar.W/2 - 2, Y: bar.Y, W: 4, H: 4}, tone.Work, 2)
		case p.complete[i]:
			ink.Fill(bar, tone.Work, 2)
		default:
			ink.Fill(bar, tone.Fill2, 2)
		}
	}
}

func planTitle(text string, width, size float32) string {
	words := strings.Fields(text)
	if len(words) < 3 || width <= 0 {
		return text
	}
	look := s.Of(s.Font(UIFont), s.FontSize(size), s.FontWeight(500))
	fits := func(s string) bool { return ui.ShapeText(s, look, 0).Width <= width }
	if fits(text) {
		return text
	}
	end := "… " + words[len(words)-1]
	if len(words) > 3 {
		if title := words[0] + " " + words[1] + end; fits(title) {
			return title
		}
	}
	return words[0] + end
}

func (a *App) planLine(t *talk) {
	plan := ui.NewMemo(func() planNow {
		a.on()
		return t.plan()
	})
	ui.Show(func() bool { return plan.Get().all > 0 }, func() {
		a.inColumn(func() {
			tap(func() string { p := plan.Get(); return "Plan, " + p.count() + ", " + p.words }, func() { t.plans.Set(true) }).
				Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Gap(4), s.PaddingTop(8), s.PaddingBottom(4)).Children(func() {
				stack := func() bool { return fewLetters(t.page().Width, a.scale()) }
				count := func() {
					txt(func() string {
						p := plan.Get()
						if p.now >= 0 && t.page().Width >= oneColumn*a.scale() {
							return "Step " + p.count()
						}
						return p.count()
					}, fontResult, tone.Text2).Style(s.NoShrink(true), tabular)
					Icon("chevron-down", 18, tone.Text3)
				}
				row(s.Gap(8)).Children(func() {
					field := column(s.Grow(1), s.Basis(0), s.MinWidth(0))
					room, size := field.Size(), textSize(font.Line)
					field.Children(func() {
						line(func() string { return planTitle(plan.Get().words, room.Get().Width, size()) }, font.Line, tone.Text).
							Style(s.SingleLine(true), s.FontWeight(500), s.TextAlign(s.Start)).TruncateMiddle()
					})
					ui.Show(func() bool { return !stack() }, count)
				})
				row(s.Gap(8)).Children(func() {
					meter := ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(8)).Draw(func(p *ui.Painter, r ui.Rect) {
						plan.Get().draw(p, r)
					})
					ui.Watch(plan.Get, func(_, _ planNow) { meter.Repaint() })
					ui.Show(stack, count)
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
