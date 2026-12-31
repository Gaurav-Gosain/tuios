package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func (a *App) openStep(t *talk, key string) {
	if a.isWide() {
		a.change(func() { t.beside = key })
		return
	}
	r := t.r
	r.Kind, r.Label = routeStep, key
	a.Open(r, false)
}

func (a *App) besideTalk() bool {
	a.on()
	top, over := a.top()
	if !over || top.Kind != routeTalk || !a.wide() {
		return false
	}
	t := a.talks[top.key()]
	return t != nil && t.beside != ""
}

func (a *App) stepPage(r Route) {
	t := a.talkOf(r)
	a.stepFull(t, r.Label, func() { a.back() })
}

func (a *App) stepFull(t *talk, key string, leave func()) {
	ui.DynamicOn(func() uint64 {
		a.on()
		if at := t.stepRowOf(key); at != nil {
			if at.work != nil {
				return stepsSig(at.work.steps)
			}
			return stepsSig(at.steps)
		}
		return 0
	}, func(sig uint64) {
		at := t.stepRowOf(key)
		if at == nil {
			a.fullHead("This step is not here now.", "", tone.Text2, "", leave)
			return
		}
		steps := at.steps
		if at.work != nil {
			files, _, _ := changedFiles(at.work.steps)
			total := changedResult(at.work.steps)
			a.fullHead(plural(len(files), "file changed", "files changed"), total, tone.Text2, "", leave)
			a.changesFull(t, at.work.steps, total)
			return
		}
		st := &steps[len(steps)-1]
		f := faceOfStep(turn{}, at)
		clr := f.resultClr
		if clr == tone.Text3 {
			clr = tone.Text2
		}
		all, from := outputOf(st)
		switch {
		case st.Diff != nil:
			a.fullHead(f.words.String(), f.result, clr, "", leave)
			a.changesFull(t, steps, f.result)
		case len(steps) > 1:
			a.fullHead(f.words.String(), f.result, clr, "", leave)
			a.readsFull(t, steps)
		default:
			copied := all
			if stepAction(st) == transcriptview.ActionCommand {
				copied = strings.TrimSpace(st.ExactCommand() + "\n" + all)
			}
			a.fullHead(f.words.String(), f.result, clr, copied, leave)
			a.outputFull(t, st, all, from)
		}
	})
}

func (a *App) fullHead(title, result string, clr s.Color, copied string, leave func()) {
	row(s.NoShrink(true), s.MinHeight(68), s.PaddingLeft(func() float32 {
		if a.wide() {
			return margin
		}
		return 8
	}), s.PaddingRight(8), s.Gap(4)).Children(func() {
		ui.Show(func() bool { return !a.wide() }, func() { iconButton("chevron-left", "Back", leave) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			line(title, font.Header, tone.Text).Role(ui.RoleHeading)
			if result != "" {
				resultText(result, clr).Style(shortLine())
			}
		})
		if copied != "" {
			iconButton("copy", "Copy all", func() { a.copy(copied) })
		}
		ui.Show(a.wide, func() { iconButton("x", "Close", leave) })
	})
}

func (a *App) outputFull(t *talk, st *appui.Step, all, from string) {
	var command [][]ui.Span
	if stepAction(st) == transcriptview.ActionCommand {
		command = commandSpans(st.ExactCommand())
	}
	cmd := len(command)
	lines := make([]string, cmd)
	if all != "" {
		lines = append(lines, textLines(all)...)
	}
	failed := st.Status == transcriptview.StatusError
	first := len(lines)
	if from != "" {
		first -= len(textLines(from))
	}
	type numbered struct {
		n    int
		text string
	}
	rows := make([]numbered, len(lines))
	for i, l := range lines {
		rows[i] = numbered{i, l}
	}
	var list *ui.ListElement[numbered, int]
	if failed && len(lines) > wellLines {
		row(s.NoShrink(true), s.Gap(4), s.Padding(4, margin, 8, margin)).Children(func() {
			at := ui.NewSignal(0)
			for i, x := range []struct {
				label string
				do    func()
			}{
				{"First error", func() { list.ScrollTo(first, s.Start) }},
				{"All output", func() { list.ScrollTo(0, s.Start) }},
				{"End", func() { list.ScrollTo(len(rows)-1, s.End) }},
			} {
				tap(x.label, func() { at.Set(i); x.do() }).AccessSelected(func() bool { return at.Get() == i }).Style(s.PaddingX(16), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
					if at.Get() == i {
						return tone.Fill2
					}
					return s.Transparent
				})).Children(func() { txt(x.label, font.Section, tone.Text) })
			}
		})
	}
	box := column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Selectable()
	box.Children(func() {
		list = ui.List(rows, func(x numbered) int { return x.n }, func(x numbered, _ ui.ListRow) {
			if x.n < cmd {
				coded(prompted(x.n, command[x.n]), fontCode).Style(s.PaddingX(margin), s.PaddingBottom(4))
				return
			}
			fullLine(x.text, failed)
		}).EstimatedRowHeight(fontCode.Line)
		list.Style(s.Grow(1), s.Basis(0), s.Padding(4, 0, 16, 0))
		if failed && first > cmd {
			list.ScrollTo(max(0, first-1), s.Start)
		}
	})
	a.askAbout(t, box, func() string {
		if from == "" {
			return st.ExactCommand()
		}
		return strings.Join(firstLines(from, 4), "\n")
	})
}

func fullLine(l string, failed bool) {
	if l == "" {
		l = " "
	}
	outputText(l, failed).Style(s.PaddingX(margin))
}

func (a *App) askAbout(t *talk, box ui.Element, some func() string) {
	safe := ui.Current().SafeArea()
	column(s.NoShrink(true), s.Padding(8, margin, 0, margin), s.PaddingBottom(func() float32 { return max(12, safe.Get().Bottom) })).Children(func() {
		button("Ask about these lines", lookPlain, func() {
			text := ui.Untrack(func() string { return selected(box) })
			if text == "" {
				text = some()
			}
			a.quote(t, text)
			if !a.isWide() {
				a.back()
			}
		})
	})
}

func selected(box ui.Element) string {
	var out []string
	for _, p := range box.SelectedTexts() {
		if r := []rune(p.Text); p.Start < p.End && p.End <= len(r) {
			out = append(out, string(r[p.Start:p.End]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func (a *App) changedHead(t *talk, st appui.Step, total string, many bool) {
	file := stepFile(&st)

	row(s.Wrap(true), s.Justify(s.End), s.PaddingX(margin), s.MinHeight(touch), s.GapX(8)).Children(func() {
		txt(file, font.Section, tone.Text).Style(s.Grow(1), s.MinWidth(0), s.PaddingY(4), s.TextAlign(s.Start))
		if result := changedResult([]appui.Step{st}); many || result != total {
			resultText(result, tone.Text3).Style(s.NoShrink(true))
		}
		if at := a.filePath(t, file); at != "" {
			wellButton("Open", func() { a.openTalkFile(t, at) }).Description(file)
		}
		wellButton("Changes", func() { a.openChange(t.r, st.Diff, file) }).Description(file).Style(s.PaddingX(4), s.MarginRight(-4))
	})

}

func (a *App) changesFull(t *talk, steps []appui.Step, total string) {
	type change struct {
		step   *appui.Step
		hunks  []review.Hunk
		digits int
	}
	type part struct {
		file       *change
		hunk, line int
	}
	var parts []part
	var last *appui.Step
	count := 0
	for i := range steps {
		st := &steps[i]
		if st.Diff == nil || st.Status == transcriptview.StatusError {
			continue
		}
		count++
		last = st
		hunks := stepHunks(st.Diff)
		f := &change{st, hunks, hunkDigits(hunks)}
		parts = append(parts, part{f, -1, -1})
		for j, h := range hunks {
			parts = append(parts, part{f, j, -1})
			for k := range h.Lines {
				parts = append(parts, part{f, j, k})
			}
		}
		if st.Diff.Truncated {
			parts = append(parts, part{f, -1, 0})
		}
	}
	if last == nil {
		return
	}
	box := column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Selectable()
	box.Children(func() {
		ui.List(parts, func(p part) part { return p }, func(p part, _ ui.ListRow) {
			f := p.file
			switch {
			case p.hunk < 0 && p.line < 0:
				a.changedHead(t, *f.step, total, count > 1)
			case p.hunk < 0:
				diffCut()
			case p.line < 0:
				hunkRow(&f.hunks[p.hunk])
			default:
				drawStepLine(f.hunks[p.hunk].Lines[p.line], &f.step.Diff.Hunks[p.hunk].Lines[p.line], f.digits, false)
			}
		}).EstimatedRowHeight(22).Style(s.Grow(1), s.Basis(0))
	})
	a.askAbout(t, box, func() string { return stepFile(last) })
}

func (a *App) readsFull(t *talk, steps []appui.Step) {
	box := column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Selectable()
	box.Children(func() {
		ui.List(steps, func(st appui.Step) string { return st.ID }, func(st appui.Step, _ ui.ListRow) {
			column(s.PaddingBottom(18)).Children(func() {
				a.fileRow(t, &st)
				if all, _ := outputOf(&st); all != "" {
					column(s.Background(tone.Well)).Children(func() {
						wideText(func() {
							for _, l := range textLines(all) {
								codeLine(l, tone.Text2)
							}
						})
					})
				} else if st.Kind == transcriptview.KindThinking {
					thoughts([]appui.Step{st}, tone.Text)
				}
			})
		}).EstimatedRowHeight(240).Style(s.Grow(1), s.Basis(0))
	})
	a.askAbout(t, box, func() string { return stepFile(&steps[len(steps)-1]) })
}
