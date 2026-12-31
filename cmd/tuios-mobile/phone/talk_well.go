package phone

import (
	"path"
	"regexp"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const wellLines = 12

func panel(content func()) ui.Element {
	return column(s.Margin(4, 0, 12, 0), s.Radius(cardRound), s.Background(tone.Well), s.Overflow(s.Clip)).Children(content)
}

func wideText(content func()) {
	el := withMark(ui.Column().Style(columnStyle, s.Overflow(s.ScrollX)), MarkWide)
	fadeToolEdges(el, transientScroll(el, true))
	el.Children(func() {
		ui.Column().Style(columnStyle, s.NoShrink(true), s.MinWidth(s.Percent(100)), s.Padding(12, 0, 16, 0)).Selectable().Children(content)
	})
}

func fadeToolEdges(el ui.Element, sc *ui.ScrollState) {
	type edges struct {
		width       float32
		left, right bool
	}
	size := el.Size()
	ui.Watch(func() edges {
		return edges{size.Get().Width, sc.X() > 1, sc.MaxX()-sc.X() > 1}
	}, func(e, _ edges) {
		if e.width <= 0 || !e.left && !e.right {
			el.Mask()
			return
		}
		left, right := tone.White, tone.White
		if e.left {
			left = s.Transparent
		}
		if e.right {
			right = s.Transparent
		}
		side := min(0.5, 24/e.width)
		el.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: left, At: 0}, {Color: tone.White, At: side},
			{Color: tone.White, At: 1 - side}, {Color: right, At: 1},
		}}})
	})
}

func block(words string, content func()) {
	readsAs(column(columnStyle), words).Children(func() { wideText(content) })
}

func wellFoot[V ui.StringValue](left V, right func()) (words ui.Element) {
	row(s.Wrap(true), s.Justify(s.End), s.MinHeight(touch), s.PaddingLeft(16), s.PaddingRight(4), s.Background(tone.Fill)).Children(func() {
		words = pathLine(left, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), tabular)
		right()
	})
	return words
}

func wellButton(label string, fn func()) ui.Element {
	return tap(label, fn).Style(s.PaddingX(12), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		txt(label, font.Section, tone.Text)
	})
}

func (a *App) wellCopy(text string) {
	tap("Copy", func() { a.copy(text) }).Style(s.Size(s.Px(touch)), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("copy", 18, tone.Text2) })
}

func (a *App) liveWell(st *appui.Step, w said) {
	if st.Diff != nil && len(st.Diff.Hunks) > 0 {
		panel(func() { wideText(func() { diffLines(st.Diff, wellLines) }) }).AccessHidden(true)
		return
	}
	cmd := st.ExactCommand()
	if stepAction(st) != transcriptview.ActionCommand || cmd == w.object {
		return
	}
	panel(func() { block("", func() { commandLines(cmd, wellLines) }) })
}

func commandLines(cmd string, most int) {
	lines := commandSpans(cmd)
	for i, l := range lines[:min(most, len(lines))] {
		coded(prompted(i, l), font.Command).Style(s.NoWrap(true), s.PaddingX(16), s.MinHeight(font.Command.Line))
	}
}

func textLines(text string) []string {
	return strings.Split(strings.TrimRight(strings.ReplaceAll(text, "\t", "    "), "\n"), "\n")
}

func firstLines(text string, most int) []string {
	list := textLines(text)
	return list[:min(most, len(list))]
}

func codeLine(text string, clr s.Color) {
	mono(text, fontCode, clr).Style(s.NoWrap(true), s.PaddingX(16), s.MinHeight(fontCode.Line))
}

var errorLine = regexp.MustCompile(`^\s*(--- FAIL|FAIL|error|Error|panic:|E  |[^\s:]+\.\w+:\d+(:\d+)?: )`)

func outputLine(l string, failed bool) {
	outputText(l, failed).Style(s.NoWrap(true), s.PaddingX(16), s.MinHeight(fontCode.Line))
}

func outputText(l string, failed bool) ui.Element {
	word, rest, _ := strings.Cut(l, " ")
	switch {
	case failed && errorLine.MatchString(l):
		return mono(l, fontCode, tone.Err)
	case word == "ok" || word == "PASS":
		return ui.RichText(func() {
			ui.Text(word).Style(s.TextColor(tone.Ok))
			ui.Text(" " + rest)
		}).Style(monoFace(fontCode), s.TextColor(tone.Text2))
	}
	return mono(l, fontCode, tone.Text2)
}

func stepBody(content func()) {
	column(s.MarginBottom(8), s.Radius(0, 0, cardRound, cardRound), s.Background(tone.Well), s.Overflow(s.Clip)).Children(content)
}

func (a *App) stepWell(t *talk, key string, at *talkRow) {
	st := &at.steps[len(at.steps)-1]
	full := func() { a.openStep(t, key) }
	act := stepAction(st)
	switch {
	case st.Kind == transcriptview.KindThinking:
		stepBody(func() { thoughts(at.steps, tone.Text2) })
	case len(st.Questions) > 0:
		stepBody(func() { askedWell(st) })
	case act == transcriptview.ActionEdit && st.Diff != nil:
		_, added, removed := changedFiles(at.steps)
		stepBody(func() {
			block(inWords("Change in "+path.Base(stepFile(st)), lineChange(&transcriptview.Diff{Added: added, Removed: removed})), func() {
				left := 2 * wellLines
				for i := range at.steps {
					if d := at.steps[i].Diff; d != nil && left > 0 {
						left -= diffLines(d, left)
					}
				}
			})
			file := stepFile(st)
			wellFoot(func() string {
				if a.scale() >= largeText && fewLetters(t.page().Width, a.scale()) {
					return path.Base(file)
				}
				return file
			}, func() { wellButton("Review", full).Description(file) }).AccessHidden(true)
		})
	case act == transcriptview.ActionRead && len(at.steps) > 1:
		stepBody(func() {
			column(s.PaddingY(4)).Children(func() {
				for i := range at.steps {
					a.fileRow(t, &at.steps[i])
				}
			})
			wellFoot(plural(len(at.steps), "file", "files"), func() { wellButton("Show all", full) })
		})
	case act == transcriptview.ActionSearch && st.Result != nil && strings.TrimSpace(st.Result.Text) != "":
		found := places(st.Result.Text)
		stepBody(func() {
			shown := 0
			block("", func() { shown = foundLines(found, st.Target, wellLines) })
			words := plural(len(found), "file", "files")
			if shown < len(found) {
				words = itoa(shown) + " of " + words
			}
			wellFoot(words, func() { wellButton("Show all", full) })
		})
	default:
		stepBody(func() { a.outputWell(t, st, full) })
	}
}

func thoughts(steps []appui.Step, clr s.Color) {
	column(s.Padding(14, 16), s.Gap(10)).Selectable().Children(func() {
		for i := range steps {
			txt(strings.TrimSpace(steps[i].Text), font.Line, clr)
		}
	})
}

func outputOf(st *appui.Step) (all, from string) {
	if st.Result == nil {
		return "", ""
	}
	all = strings.TrimRight(st.Result.Text, "\n")
	if st.Status == transcriptview.StatusError {
		return all, strings.TrimRight(transcriptview.FailureOutput(all), "\n")
	}
	return all, all
}

func (a *App) outputWell(t *talk, st *appui.Step, full func()) {
	act := stepAction(st)
	command := act == transcriptview.ActionCommand
	all, out := outputOf(st)
	n := 0
	if all != "" {
		n = len(textLines(all))
	}
	block("", func() {
		switch {
		case command:
			commandLines(st.ExactCommand(), wellLines)
		case st.Target != "" && act != transcriptview.ActionRead:
			codeLine(st.Target, tone.Text)
		}
		if out != "" {
			for _, l := range firstLines(out, wellLines) {
				outputLine(l, st.Status == transcriptview.StatusError)
			}
		}
	})
	foot, copied := ended(st), all
	switch {
	case act == transcriptview.ActionRead:
		foot = st.Target
	case foot == "" && n > 0:
		foot = plural(n, "line", "lines")
	case foot == "" && command && st.Result != nil:
		foot = "No output"
	}
	if command {
		copied = st.ExactCommand()
	}
	wellFoot(foot, func() {
		if copied != "" {
			a.wellCopy(copied)
		}
		if n > wellLines || out != all {
			wellButton("All output", full)
		}
		if at := a.filePath(t, st.Target); act == transcriptview.ActionRead && at != "" {
			wellButton("Open", func() { a.openTalkFile(t, at) })
		}
	})
	if st.Result != nil && st.Result.Truncated {
		txt("The rest is in the terminal.", font.Small, tone.Text3).Style(s.Padding(8, 16))
	}
}

func (a *App) fileRow(t *talk, st *appui.Step) {
	name := stepFile(st)
	at := a.filePath(t, name)
	content := func() {
		line(path.Base(name), font.Line, tone.Text).Style(s.NoShrink(true), s.MaxWidth(s.Percent(60)))
		line(path.Dir(name), font.Small, tone.Text3).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		if r := transcriptview.StepResult(&st.Entry, st.Result); r != "" {
			resultText(r, tone.Text3).Style(s.NoShrink(true))
		}
	}
	style := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(10), s.PaddingX(16), s.MinHeight(touch))
	if at == "" {
		readsAs(ui.Row().Style(style), inWords(name, transcriptview.StepResult(&st.Entry, st.Result))).Children(content)
		return
	}
	tap("Open "+name, func() { a.openTalkFile(t, at) }).Style(style).Children(content)
}

func (a *App) filePath(t *talk, name string) string {
	if a.Hooks.Files == nil || name == "" {
		return ""
	}
	if path.IsAbs(name) {
		return name
	}
	if ag := a.rowAt(t.r).Agent; ag != nil && path.IsAbs(ag.Cwd) {
		return path.Join(ag.Cwd, name)
	}
	return ""
}

func (a *App) openTalkFile(t *talk, at string) {
	a.Open(Route{Kind: routeFile, Machine: t.r.Machine, Label: at, Title: path.Base(at)}, false)
}
