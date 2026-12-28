package phone

import (
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	// stepSign is the width of the sign of a step, and stepIndent where its
	// words start.
	stepSign   = 22
	stepIndent = stepSign + 12
)

var (
	fontStep   = appui.Font{Size: 16, Line: 22, Weight: 400}
	fontResult = appui.Font{Size: 14, Line: 22, Weight: 400}
	fontCode   = appui.Font{Size: 13, Line: 20, Weight: 400}
	tabular    = s.FontFeatures("cv11, ss01, tnum")
	foldStyle  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(12), s.MinHeight(touch), s.PaddingX(8), s.MarginX(-8), s.Radius(12))
)

func (a *App) turnRow(t *talk, x turn, r ui.ListRow) {
	r.Element().Role(ui.RoleGroup)
	top, bottom := float32(0), float32(0)
	switch x.kind {
	case rowPrompt:
		top, bottom = 20, 12
	case rowPicture:
		top, bottom = 8, 8
	case rowProse:
		top, bottom = 8, 10
	case rowPlan, rowStop, rowChanged, rowLimit, rowAside:
		top, bottom = 10, 10
	case rowError:
		if at := t.at[x.key]; at != nil && !at.fixed {
			top, bottom = 10, 10
		}
	}
	row(s.Justify(s.Center), s.PaddingX(margin)).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth), s.Padding(top, 0, bottom, 0)).Children(func() {
			switch at := t.at[x.key]; {
			case x.kind == rowLive:
				a.workingRow(t)
			case x.kind == rowHelpers:
				a.helpersRow(t)
			case at != nil:
				a.talkRow(t, x, at)
			}
		})
	})
}

func (a *App) talkRow(t *talk, x turn, at *talkRow) {
	e := at.entry
	switch x.kind {
	case rowPrompt:
		a.promptBlock(t, e)
	case rowPicture:
		a.toolPictures(t, []appui.Entry{e}, e.Role == transcriptview.RoleUser)
	case rowProse:
		a.helperUpdates(t, x.key)
		a.prose(e.Text)
		if e.Truncated {
			txt("The rest is in the terminal.", font.Small, tone.Text3).Style(s.PaddingTop(6))
		}
	case rowPlan:
		column(s.Radius(18), raisedStyle, s.Padding(16, 18), s.Gap(10)).Children(func() {
			txt("Plan", font.Section, tone.Text2)
			text := e.Plan
			if text == "" {
				text = e.Text
			}
			a.prose(text)
		})
	case rowError:
		if at.fixed {
			a.pastError(t, x.key, e)
			return
		}
		row(s.Gap(12), s.Align(s.Start)).Children(func() {
			signBox(func() { Icon("circle-alert", 20, tone.Err) })
			txt(transcriptview.EventWords(&e), fontStep, tone.Err).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Selectable()
		})
	case rowAside:
		a.asideRow(t, x.key, e)
	case rowCompact:
		a.compactRow(t, x.key, e)
	case rowLimit:
		a.limitRow(t, e)
	case rowStop:
		txt("You stopped the agent.", font.Small, tone.Text3).Style(s.TextAlign(s.Center))
	case rowWork:
		a.workRow(t, x.key, at.work)
	case rowBefore:
		a.beforeRow(t, x.key, at)
	case rowStep:
		a.stepRow(t, x, at)
	case rowChanged:
		a.changedRow(t, x.key, at.work)
	case rowFoot:
		a.answerFoot(t, e)
	}
}

func signBox(sign func()) {
	scale := textScale()
	ui.Box().Style(s.Width(func() s.Length { return s.Px(stepSign * min(max(scale(), 1), 1.5)) }), s.MinHeight(func() s.Length { return s.Px(fontStep.Line * scale()) }), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(sign)
}

func foldSign(open func() bool) {
	signBox(func() {
		ui.Show(open, func() { Icon("chevron-down", 18, tone.Text3) }, func() { Icon("chevron-right", 18, tone.Text3) })
	})
}

// workRow is the line of the whole work of a turn.
func (a *App) workRow(t *talk, key string, w *turnWork) {
	words := func() said {
		a.clock.Get()
		return workSaid(w, a.now())
	}
	open := func() bool { a.on(); return t.shows(key) }
	tap(func() string { return words().String() }, func() { a.folded(t, key) }).Expanded(open).Style(foldStyle).Children(func() {
		foldSign(open)
		ui.RichText(func() {
			ui.Text(func() string { return words().verb }).Style(s.FontWeight(600), s.TextColor(tone.Text))
			ui.Text(func() string {
				if o := words().object; o != "" {
					return " · " + o
				}
				return ""
			}).Style(s.TextColor(tone.Text3))
		}).Style(face(fontStep), tabular, s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start), s.MaxLines(3))
	})
}

func (a *App) beforeRow(t *talk, key string, at *talkRow) {
	words := plural(at.hidden, "step", "steps") + " before"
	open := func() bool { a.on(); return t.shows(key) }
	when := ""
	if w := at.work; w.start > 0 {
		when = clockOf(a.now(), w.start)
		if to := clockOf(a.now(), w.end); to != when {
			when += " to " + to
		}
	}
	tap(words, func() { a.folded(t, key) }).Expanded(open).Style(foldStyle).Children(func() {
		signBox(func() { Icon("fold-vertical", 20, tone.Text3) })
		line(words, fontStep, tone.Text).Style(s.FontWeight(500), s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
		if when != "" {
			txt(when, fontResult, tone.Text3).Style(s.NoShrink(true), tabular)
		}
	})
}

var stepIcons = map[transcriptview.Action]string{
	transcriptview.ActionThinking: "brain", transcriptview.ActionEdit: "file-pen", transcriptview.ActionCreate: "file-plus",
	transcriptview.ActionRead: "file-text", transcriptview.ActionSearch: "search", transcriptview.ActionCommand: "terminal",
	transcriptview.ActionWeb: "globe", transcriptview.ActionWait: "history", transcriptview.ActionQuestion: "circle-help",
	transcriptview.ActionHelper: "users", transcriptview.ActionMail: "mail", transcriptview.ActionPicture: "image",
}

func stepIcon(st *appui.Step) string {
	name := stepIcons[transcriptview.StepAction(&st.Entry)]
	switch {
	case name == "" && len(st.Images) > 0:
		return "image"
	case name == "":
		return "ellipsis"
	}
	return name
}

// stepFace is how a step looks when it is closed.
type stepFace struct {
	words  said
	result string
	// why is the first error line of a failure that still stands.
	why string
	// under is what the person chose.
	under string
	// when is the time of a question.
	when            int64
	sign, resultClr s.Color
}

func faceOfStep(x turn, at *talkRow) stepFace {
	st := &at.steps[len(at.steps)-1]
	when := transcriptview.StepDone
	switch {
	case x.runs:
		when = transcriptview.StepRuns
	case x.waits:
		when = transcriptview.StepAsked
	}
	f := stepFace{words: stepsSaid(at.steps, when), result: stepsResult(at.steps), sign: tone.Text3, resultClr: tone.Text3}
	switch st.Status {
	case transcriptview.StatusError:
		f.why = firstError(st)
		if at.fixed {
			f.result = "Failed, fixed later"
			break
		}
		f.sign, f.resultClr = tone.Err, tone.Err
	case transcriptview.StatusRunning:
		switch {
		case x.waits:
			f.result, f.resultClr = "Waiting for you", tone.Need
		case !x.runs && !x.last:
			f.result = "No result"
		}
	default:
		if strings.HasSuffix(f.result, " pass") {
			f.resultClr = tone.Ok
		}
	}
	if stepAction(st) == transcriptview.ActionQuestion && st.Status == transcriptview.StatusOK && f.result != "" {
		f.under, f.result = f.result, ""
		if st.At > 0 {
			f.when = st.At
		}
	}
	return f
}

// resultText shows a result: added lines in green and removed ones in red.
func resultText(result string, clr s.Color) ui.Element {
	return ui.RichText(func() {
		for i, part := range strings.Split(result, " ") {
			c := clr
			if len(part) > 1 && part[1] >= '0' && part[1] <= '9' {
				switch part[0] {
				case '+':
					c = tone.Ok
				case '-':
					c = tone.Err
				}
			}
			if i > 0 {
				part = " " + part
			}
			ui.Text(part).Style(s.TextColor(c))
		}
	}).Style(face(fontResult), tabular)
}

func saidText(w said, strong bool) ui.Element {
	verb, light, heavy := tone.Text2, s.Weight(400), s.Weight(500)
	if strong {
		verb, light, heavy = tone.Text, 600, 600
	}
	return ui.RichText(func() {
		ui.Text(w.verb).Style(s.TextColor(verb), s.FontWeight(light))
		if w.object != "" {
			ui.Text(" "+w.object).Style(s.TextColor(tone.Text), s.FontWeight(heavy))
		}
	}).Style(face(fontStep), s.TextAlign(s.Start), shortLine())
}

func (a *App) stepRow(t *talk, x turn, at *talkRow) {
	key, f := x.key, faceOfStep(x, at)
	open := func() bool { a.on(); return t.open[key] }
	can := !x.runs && hasMore(at)
	label := f.words.String()
	for _, more := range []string{f.result, f.why, f.under} {
		if more != "" {
			label += ", " + more
		}
	}
	style := s.Of(foldStyle, s.Align(s.Start), s.PaddingY(11), s.Background(func() s.Color {
		a.on()
		if t.beside == key && a.wide() {
			return tone.Fill
		}
		return s.Transparent
	}))
	content := func() { a.stepLine(x, at, f, open) }
	if can {
		tap(label, func() { a.unfold(t, key) }).Expanded(open).Style(style).Children(content)
	} else {
		st := &at.steps[len(at.steps)-1]
		readsAs(ui.Row().Style(style), func() string {
			if !x.runs {
				return label
			}
			a.clock.Get()
			return inWords(label, lineChange(st.Diff), forHowLong(a.now(), st.At*int64(time.Millisecond)))
		}).Children(content)
	}
	if len(at.images) > 0 {
		column(s.PaddingLeft(stepIndent), s.PaddingBottom(8)).Children(func() { a.toolPictures(t, at.images, false) })
	}
	switch {
	case x.runs:
		t.live = key
		a.liveWell(&at.steps[len(at.steps)-1], f.words)
	case can:
		if t.live == key {
			t.live = ""
			a.settle(&at.steps[len(at.steps)-1], said{})
		}
		ui.Show(open, func() { a.stepWell(t, key, at) })
	}
}

// stepLine is the line of a step. With large text its result goes under its
// words.
func (a *App) stepLine(x turn, at *talkRow, f stepFace, open func() bool) {
	st := &at.steps[len(at.steps)-1]
	since := st.At * int64(time.Millisecond)
	signBox(func() {
		if x.runs {
			ring(18, tone.Work)
			return
		}
		Icon(stepIcon(st), 20, f.sign)
	})
	a.stepWords(func() {
		saidText(f.words, x.runs).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
	}, func() {
		switch {
		case x.runs && since > 0:
			txt(func() string { a.clock.Get(); return Age(a.now(), since, true) }, fontResult, tone.Text3).Style(s.NoShrink(true), s.NoWrap(true), tabular, s.TextAlign(s.Start))
		case f.when > 0:
			txt(func() string { a.clock.Get(); return clockOf(a.now(), f.when) }, fontResult, tone.Text3).Style(s.NoShrink(true), tabular)
		case f.result != "":
			resultText(f.result, f.resultClr).Style(s.NoShrink(true), s.TextAlign(s.Start))
		}
	}, func() {
		if f.why != "" {
			ui.Show(func() bool { return !open() }, func() {
				mono(f.why, fontCode, f.sign).Style(shortLine(), s.TextAlign(s.Start))
			})
		}
		if f.under != "" {
			ui.RichText(func() {
				chose, what := "", f.under
				if rest, ok := strings.CutPrefix(f.under, "You chose "); ok {
					chose, what = "You chose ", rest
				}
				ui.Text(chose).Style(s.TextColor(tone.Text2))
				ui.Text(what).Style(s.TextColor(tone.Text), s.FontWeight(500))
			}).Style(face(fontStep), s.TextAlign(s.Start), shortLine())
		}
	})
}

// stepWords puts the words of a step beside its result, or over it with large
// text, and what belongs to them under both.
func (a *App) stepWords(words, result, under func()) {
	large := ui.NewMemo(func() bool { return a.scale() >= largeText })
	column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
		ui.DynamicOn(large.Get, func(large bool) {
			if large {
				row(s.Align(s.Start)).Children(words)
				result()
				return
			}
			row(s.Align(s.Baseline), s.Gap(12)).Children(func() {
				words()
				result()
			})
		})
		under()
	})
}

func hasMore(at *talkRow) bool {
	if len(at.steps) > 1 {
		return true
	}
	st := &at.steps[0]
	if st.Kind == transcriptview.KindThinking {
		return strings.TrimSpace(st.Text) != ""
	}
	return st.Diff != nil || st.Target != "" || st.Command != "" || st.Result != nil && strings.TrimSpace(st.Result.Text) != ""
}

// ring is the sign of the step that runs: the only thing that moves.
func ring(size float32, clr s.Color) {
	const turnTime = 1100
	ui.Box().Style(s.Size(s.Px(size))).Draw(func(p *ui.Painter, r ui.Rect) {
		from := float32(0)
		if !p.ReduceMotion() {
			from = float32(p.Now().UnixMilli()%turnTime) / turnTime * 360
			beats(p, beat)
		}
		cx, cy, out := r.X+r.W/2, r.Y+r.H/2, r.W/2
		path := new(ui.Path).Circle(cx, cy, out).Circle(cx, cy, out-2.5).FillRule(ui.EvenOdd)
		p.FillPathConicGradient(path, ui.ConicGradient{Angle: from, Stops: []ui.GradientStop{{Color: clr.Alpha(0.12)}, {Color: clr, At: 1}}})
	})
}

// workingRow says that the agent works while no step runs.
func (a *App) workingRow(t *talk) {
	words := func() string {
		a.on()
		if ag := a.rowAt(t.r).Agent; ag != nil && strings.TrimSpace(ag.Message) != "" {
			return oneLine(ag.Message, 200)
		}
		return "Working"
	}
	row(foldStyle).Children(func() {
		signBox(func() { ring(18, tone.Work) })
		line(words, fontStep, tone.Text).Style(s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0))
	})
}

// changedRow is what a finished turn changed, with a way to see all of it.
func (a *App) changedRow(t *talk, key string, w *turnWork) {
	files, _, _ := changedFiles(w.steps)
	words, result := plural(len(files), "file changed", "files changed"), changedResult(w.steps)
	says := func() {
		Icon("file-pen", 20, tone.Text2)
		readsAs(row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Wrap(true), s.GapX(10)), inWords(words, result)).Children(func() {
			txt(words, font.Header, tone.Text).Style(tabular)
			if result != "" {
				resultText(result, tone.Text3)
			}
		})
	}
	review := func() {
		tap("Review "+words, func() { a.openStep(t, key) }).Style(s.MinHeight(46), s.PaddingX(18), s.Radius(15), s.Background(tone.Fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			txt("Review", font.Header, tone.Text)
		})
	}
	ui.DynamicOn(func() bool { return fewLetters(t.page().Width, a.scale()) }, func(narrow bool) {
		if narrow {
			column(raisedStyle, s.Radius(20), s.Padding(14, 14, 14, 14), s.Gap(14)).Children(func() {
				row(s.Gap(12), s.PaddingX(4)).Children(says)
				review()
			})
			return
		}
		row(raisedStyle, s.Radius(20), s.Padding(6, 6, 6, 18), s.Gap(12), s.MinHeight(58)).Children(func() {
			says()
			review()
		})
	})
}

// answerFoot is what a person does with an answer: copy it, or write about it.
func (a *App) answerFoot(t *talk, e appui.Entry) {
	button := func(name, label string, fn func()) {
		tap(label, fn).Style(s.Size(s.Px(touch)), s.Radius(14), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(name, 19, tone.Text3) })
	}
	row(s.MarginX(-12), s.PaddingBottom(4)).Children(func() {
		button("copy", "Copy the answer", func() { a.copy(e.Text) })
		button("quote", "Quote the answer", func() { a.quote(t, e.Text) })
		button("history", "Go back to a checkpoint", a.over(t.r, routeCheckpoints))
		ui.Box().Style(s.Grow(1))
		if e.At > 0 {
			txt(func() string {
				a.clock.Get()
				return clockOf(a.now(), e.At)
			}, font.Small, tone.Text3).Style(tabular, s.PaddingRight(12))
		}
	})
}

// quote puts text over the message box. The next message is about it.
func (a *App) quote(t *talk, text string) {
	if text = strings.TrimSpace(text); text != "" {
		a.addComment(t.r, replyComment{Quote: text})
	}
}

// quoteHere is quote for the conversation that shows.
func (a *App) quoteHere(text string) {
	if t := a.talkHere(); t != nil {
		a.quote(t, text)
	}
}
