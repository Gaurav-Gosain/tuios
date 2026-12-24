package phone

import (
	"encoding/binary"
	"hash/fnv"
	"path"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	liveKey = "\x00live"
	// stepsShown is how many steps of the work in hand show as lines. The ones
	// before fold into one line.
	stepsShown = 6
	liveLines  = 12
)

// turn is a row of the conversation. sig changes with its content, so that a
// row stays as it is while nothing in it changed.
type turn struct {
	key  string
	kind appui.BlockKind
	sig  uint64
	// fresh is set for the work of the turn in hand, which shows its steps.
	fresh bool
	// last is set for the row at the end, and waits when its last step waits
	// for the person.
	last, waits bool
}

type turnShape struct {
	takes       int
	works, asks bool
}

// turns are the rows, the last one the card of the step that runs now.
func (t *talk) turns(works, asks bool) []turn {
	shape := turnShape{t.takes, works, asks}
	if t.at != nil && t.shape == shape {
		return t.rows
	}
	blocks := t.conv.Blocks()
	t.shape, t.at, t.rows = shape, make(map[string]*appui.Block, len(blocks)), make([]turn, 0, len(blocks)+1)
	last := -1
	for i := range blocks {
		if blocks[i].Kind == appui.BlockPrompt {
			last = i
		}
	}
	for i := range blocks {
		b := blocks[i]
		if b.Kind == appui.BlockTodos {
			continue
		}
		fresh := (works || asks) && i > last
		if works && i == len(blocks)-1 && b.Running() != nil {
			b.Steps = b.Steps[:len(b.Steps)-1]
			if len(b.Steps) == 0 {
				continue
			}
		}
		t.at[b.Key] = &b
		t.rows = append(t.rows, turn{key: b.Key, kind: b.Kind, sig: sigOf(&b), fresh: fresh, last: i == len(blocks)-1, waits: asks && i == len(blocks)-1})
	}
	if works {
		t.rows = append(t.rows, turn{key: liveKey})
	}
	return t.rows
}

func sigOf(b *appui.Block) uint64 {
	h := fnv.New64a()
	word := func(v string) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(v)))
		_, _ = h.Write(n[:])
		_, _ = h.Write([]byte(v))
	}
	entry := func(e *appui.Entry) {
		for _, v := range []string{e.ID, e.Text, e.Plan, e.Status, e.Tool, e.Target, strconv.FormatBool(e.Truncated)} {
			word(v)
		}
		if d := e.Diff; d != nil {
			word(d.File + " " + itoa(d.Added) + " " + itoa(d.Removed) + " " + itoa(len(d.Hunks)))
		}
	}
	entry(&b.Entry)
	for i := range b.Steps {
		entry(&b.Steps[i].Entry)
		if r := b.Steps[i].Result; r != nil {
			entry(r)
		}
	}
	return h.Sum64()
}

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

func (a *App) turnRow(t *talk, x turn, _ ui.ListRow) {
	top := float32(8)
	if x.kind == appui.BlockPrompt && x.key != liveKey {
		top = 20
	}
	row(s.Justify(s.Center), s.PaddingX(margin)).Children(func() {
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(talkWidth), s.Padding(top, 0, 8, 0)).Children(func() {
			if x.key == liveKey {
				a.liveCard(t)
			} else if b := t.at[x.key]; b != nil {
				a.block(t, b, x)
			}
		})
	})
}

func (a *App) block(t *talk, b *appui.Block, x turn) {
	switch b.Kind {
	case appui.BlockPrompt:
		a.promptBlock(b.Entry)
	case appui.BlockProse:
		a.prose(b.Entry.Text)
		if b.Entry.Truncated {
			txt("The rest is in the terminal.", font.Small, tone.Text3).Style(s.PaddingTop(6))
		}
	case appui.BlockWork, appui.BlockEdit:
		a.workBlock(t, b, x)
	case appui.BlockPlan:
		column(s.Radius(18), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Padding(16, 18), s.Gap(10)).Children(func() {
			txt("Plan", font.Section, tone.Text2)
			text := b.Entry.Plan
			if text == "" {
				text = b.Entry.Text
			}
			a.prose(text)
		})
	case appui.BlockError:
		row(s.Gap(10), s.Align(s.Start)).Children(func() {
			ui.Box().Style(s.PaddingTop(2), s.NoShrink(true)).Children(func() { Icon("circle-alert", 18, tone.Err) })
			txt(b.Entry.Text, font.Line, tone.Err).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Selectable()
		})
	case appui.BlockStop:
		txt("You stopped the agent.", font.Small, tone.Text3).Style(s.TextAlign(s.Center))
	case appui.BlockImage:
		row(s.Justify(s.End)).Children(func() {
			words := "Picture"
			if im := b.Entry.Image; im != nil && im.Width > 0 {
				words += ", " + itoa(im.Width) + " by " + itoa(im.Height)
			}
			txt(words, font.Line, tone.Text2).Style(s.Padding(10, 16), s.Radius(18), s.Background(tone.Fill2))
		})
	}
}

func (a *App) promptBlock(e appui.Entry) {
	column(s.Align(s.End), s.Gap(6), s.PaddingLeft(48)).Children(func() {
		ui.Box().Style(s.Padding(10, 16), s.Radius(20, 20, 6, 20), s.Background(tone.Fill2)).Children(func() {
			txt(strings.TrimSpace(e.Text), font.Body, tone.Text).Selectable()
		})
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
	if a.markdown == nil {
		small := markdown.HeadingStyle{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4}
		a.markdown = &markdown.Options{
			Theme: &markdown.Theme{
				FontSize: font.Body.Size, Font: UIFont, CodeFont: MonoFont, LineHeight: font.Body.Line / font.Body.Size, CodeLineHeight: 1.45,
				Text: tone.Text, Muted: tone.Text2, Link: tone.Accent, Strong: tone.Text,
				Code: tone.Text, CodeBackground: tone.Fill2, CodeSize: 0.78, InlineCodeSize: 0.875,
				BlockSpacing: 0.75, ItemSpacing: 0.375, ListIndent: 1.5,
				Headings: [6]markdown.HeadingStyle{
					{Size: 1.25, Weight: 600, Top: 1, Bottom: 0.5}, {Size: 1.125, Weight: 600, Top: 1, Bottom: 0.5}, small, small, small, small,
				},
				QuoteBar: tone.Line2, QuoteText: tone.Text2, Rule: tone.Line2,
				CodeBlockBackground: tone.Well, CodeBlockRadius: 14,
				TableBorder: tone.Line2, TableHeader: tone.Fill, Checkbox: tone.Accent,
			},
			CodeBlock: a.codeBlock,
		}
	}
	return markdown.View(text, a.markdown)
}

func (a *App) codeBlock(b *markdown.CodeBlockView) {
	lang := b.Language
	if lang == "" {
		lang = "Code"
	}
	column(s.Radius(14), s.Background(tone.Well), s.Overflow(s.Clip)).Children(func() {
		row(s.Height(48), s.Padding(0, 0, 0, 14)).Children(func() {
			txt(lang, font.Small, tone.Text3).Style(s.Grow(1), s.Basis(0)).Unselectable()
			tap("Copy the code", func() { a.copy(strings.TrimSuffix(ui.Untrack(b.Code), "\n")) }).Style(s.Size(s.Px(48)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("copy", 18, tone.Text2)
			})
		})
		b.Body()
	})
}

// workBlock is a run of steps: a line for each while the agent is at that work,
// and one line that sums them up after it.
func (a *App) workBlock(t *talk, b *appui.Block, x turn) {
	n := len(b.Steps)
	lines := func(steps []appui.Step) func() {
		return func() {
			for i := range steps {
				last := &steps[i] == &b.Steps[n-1]
				a.stepRow(t, &steps[i], x.last && last, x.waits && last)
			}
		}
	}
	column(s.MarginY(-6)).Children(func() {
		fold := n
		words := b.Summary()
		switch {
		case n == 1, b.Kind == appui.BlockEdit && n <= stepsShown, x.fresh && n <= stepsShown:
			lines(b.Steps)()
			return
		case x.fresh:
			fold = n - stepsShown + 1
			words = plural(fold, "step", "steps") + " before"
		}
		open := a.isOpen(t, b.Key)
		tap(words, func() { a.unfold(t, b.Key) }).Expanded(open).Style(stepStyle).Children(func() {
			Icon(workIcon(b), 19, tone.Text2)
			txt(words, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			if f := b.Failed(); f > 0 {
				txt(itoa(f)+" failed", font.Small, tone.Err).Style(s.NoShrink(true))
			}
			chevron(open)
		})
		ui.Show(open, lines(b.Steps[:fold]))
		lines(b.Steps[fold:])()
	})
}

var stepStyle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(11), s.MinHeight(touch), s.PaddingY(6), s.Radius(12))

func chevron(open func() bool) {
	ui.Show(open, func() { Icon("chevron-up", 18, tone.Text3) }, func() { Icon("chevron-down", 18, tone.Text3) })
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + many
}

func actionIcon(act transcriptview.Action) string {
	switch act {
	case transcriptview.ActionEdit:
		return "file-pen"
	case transcriptview.ActionRead:
		return "file-text"
	case transcriptview.ActionSearch:
		return "search"
	case transcriptview.ActionCommand:
		return "terminal"
	}
	return "ellipsis"
}

func workIcon(b *appui.Block) string {
	best := transcriptview.NumActions
	for i := range b.Steps {
		if b.Steps[i].Kind == transcriptview.KindToolCall {
			best = min(best, transcriptview.ToolAction(b.Steps[i].Tool, b.Steps[i].Diff != nil))
		}
	}
	return actionIcon(best)
}

func stepIcon(st *appui.Step) string {
	if st.Kind == transcriptview.KindThinking {
		return "message-square"
	}
	return actionIcon(transcriptview.ToolAction(st.Tool, st.Diff != nil))
}

func stepTarget(st *appui.Step) string {
	if transcriptview.ShellTool(st.Tool) {
		return transcriptview.CommandLabel(st.Target)
	}
	return st.Target
}

// stepTime is the tense of the words of a step.
type stepTime int

const (
	stepDone stepTime = iota
	stepRuns
	stepAsked
)

// stepWords says what a step did, does now, or wants to do, in plain words:
// "Changed main.go", "Changing main.go", "Change main.go".
func stepWords(st *appui.Step, when stepTime) string {
	target := oneLine(stepTarget(st), 200)
	if st.Kind == transcriptview.KindThinking {
		if when == stepRuns {
			return "Thinking"
		}
		return "Thought"
	}
	if st.Diff != nil && st.Diff.File != "" {
		target = st.Diff.File
	}
	var words [3]string
	switch transcriptview.ToolAction(st.Tool, st.Diff != nil) {
	case transcriptview.ActionEdit:
		words, target = [3]string{"Changed", "Changing", "Change"}, path.Base(target)
	case transcriptview.ActionRead:
		words, target = [3]string{"Read", "Reading", "Read"}, path.Base(target)
	case transcriptview.ActionSearch:
		words = [3]string{"Searched for", "Searching for", "Search for"}
	case transcriptview.ActionCommand:
		words = [3]string{"Ran", "Running", "Run"}
	default:
		return strings.TrimSpace(st.Tool + " " + target)
	}
	if target == "" || target == "." {
		words, target = [3]string{"Used", "Using", "Use"}, st.Tool
	}
	return words[when] + " " + target
}

// stepResult is what a step gave, short enough for the end of its line.
func stepResult(st *appui.Step) string {
	if d := st.Diff; d != nil {
		var parts []string
		if d.Added > 0 {
			parts = append(parts, "+"+itoa(d.Added))
		}
		if d.Removed > 0 {
			parts = append(parts, "-"+itoa(d.Removed))
		}
		return strings.Join(parts, " ")
	}
	if st.Result == nil || st.Result.Truncated {
		return ""
	}
	n := 0
	for l := range strings.Lines(st.Result.Text) {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	switch act := transcriptview.ToolAction(st.Tool, false); {
	case act == transcriptview.ActionRead && n > 0:
		return plural(n, "line", "lines")
	case act == transcriptview.ActionSearch && n > 0:
		return plural(n, "place", "places")
	case act == transcriptview.ActionSearch:
		return "Nothing"
	}
	return ""
}

func (a *App) stepRow(t *talk, st *appui.Step, last, waits bool) {
	thought := st.Kind == transcriptview.KindThinking
	when := stepDone
	if waits && st.Status == transcriptview.StatusRunning {
		when = stepAsked
	}
	words, more := stepWords(st, when), ""
	if thought {
		more = strings.TrimSpace(st.Text)
	} else if st.Result != nil {
		more = strings.TrimRight(st.Result.Text, "\n")
	}
	result, clr := stepResult(st), tone.Text3
	switch st.Status {
	case transcriptview.StatusError:
		result, clr = "Failed", tone.Err
	case transcriptview.StatusDeclined:
		result = "Denied"
	case transcriptview.StatusRunning:
		switch {
		case waits:
			result, clr = "Waits for you", tone.Need
		case !last:
			result = "No result"
		}
	}
	key := "step-" + st.ID
	can := more != "" || st.Diff != nil || !thought && st.Target != ""
	open := a.isOpen(t, key)
	label := words
	if result != "" {
		label += ", " + result
	}
	face := func() {
		Icon(stepIcon(st), 19, tone.Text2)
		line(words, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		if result != "" {
			txt(result, font.Small, clr).Style(s.NoShrink(true), s.NoWrap(true), s.FontFeatures("cv11, ss01, tnum"))
		}
	}
	if !can {
		ui.Row().Style(stepStyle).Children(face)
		return
	}
	tap(label, func() { a.unfold(t, key) }).Expanded(open).Style(stepStyle).Children(face)
	ui.Show(open, func() {
		column(s.Radius(14), s.Background(tone.Well), s.Overflow(s.Clip), s.Margin(2, 0, 8, 0)).Children(func() {
			if st.Diff != nil {
				a.editDetail(t, st)
				return
			}
			column(s.Padding(12, 14, 14, 14), s.Gap(10)).Children(func() {
				if thought {
					txt(more, font.Line, tone.Text2).Selectable()
					return
				}
				mono(st.Target, font.Command, tone.Text).Selectable()
				if more != "" {
					mono(strings.ReplaceAll(more, "\t", "    "), small(font.Command), tone.Text2).Selectable()
				}
				if st.Result != nil && st.Result.Truncated {
					txt("The rest is in the terminal.", font.Small, tone.Text3)
				}
			})
		})
	})
}

func small(f appui.Font) appui.Font { return appui.Font{Size: 13, Line: 19, Weight: f.Weight} }

func (a *App) editDetail(t *talk, st *appui.Step) {
	d := st.Diff
	name := d.File
	if name == "" {
		name = st.Target
	}
	txt(name, font.Small, tone.Text3).Style(s.Padding(12, 14, 8, 14)).Selectable()
	diffLines(d, 0)
	if st.Status == transcriptview.StatusError || st.Status == transcriptview.StatusDeclined {
		return
	}
	hairline(14)
	tap("Review in Changes", func() { a.openChange(t.r, d, name) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.MinHeight(48), s.Padding(10, 12, 10, 14)).Children(func() {
		txt("Review in Changes", font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.TextAlign(s.Start))
		Icon("chevron-right", 18, tone.Text3)
	})
}

// openChange opens the changes of an agent at one file.
func (a *App) openChange(r Route, _ *transcriptview.Diff, name string) {
	r.Kind, r.N, r.Label = routeReview, 0, name
	a.Open(r, false)
}

// diffLines shows the lines of a change, the first most of them, or all when
// most is 0.
func diffLines(d *transcriptview.Diff, most int) {
	f := appui.Font{Size: 12.5, Line: 18, Weight: 400}
	cell := s.Of(s.NoShrink(true), s.TextAlign(s.End))
	column(s.PaddingBottom(10)).Selectable().Children(func() {
		shown := 0
		for hi, h := range d.Hunks {
			if hi > 0 {
				ui.Box().Style(s.Height(10))
			}
			was, is := h.OldStart, h.NewStart
			for _, l := range h.Lines {
				if shown++; most > 0 && shown > most {
					return
				}
				n, fg, bg := is, tone.Text2, s.Transparent
				switch l.Op {
				case "+":
					fg, bg = tone.Text, tone.Ok.Alpha(0.13)
					is++
				case "-":
					n, fg, bg = was, tone.Text, tone.Err.Alpha(0.13)
					was++
				default:
					was++
					is++
				}
				ui.Row().Style(s.Padding(0, 12, 0, 8), s.Gap(8), s.Align(s.Start), s.Background(bg)).Children(func() {
					mono(itoa(n), f, tone.Text3).Style(cell, s.Width(32)).Unselectable()
					mono(l.Op, f, fg).Style(cell, s.Width(8)).Unselectable()
					mono(strings.ReplaceAll(l.Text, "\t", "    "), f, fg).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				})
			}
		}
		if d.Truncated {
			txt("The rest of this change is in the terminal.", font.Small, tone.Text3).Style(s.Padding(8, 14, 0, 14))
		}
	})
}

// liveStep is what the agent does now, as the card says it.
type liveStep struct {
	id, words, command string
	since              int64
}

func (a *App) liveStep(t *talk) liveStep {
	if blocks := t.conv.Blocks(); len(blocks) > 0 {
		if st := blocks[len(blocks)-1].Running(); st != nil {
			l := liveStep{id: st.ID, words: stepWords(st, stepRuns), since: st.At * int64(time.Millisecond)}
			if transcriptview.ShellTool(st.Tool) {
				l.words, l.command = "Running a command", st.Target
			}
			return l
		}
	}
	l := liveStep{words: "Working"}
	if ag := a.rowAt(t.r).Agent; ag != nil && strings.TrimSpace(ag.Message) != "" {
		l.words = strings.TrimSpace(ag.Message)
	}
	return l
}

// liveCard is the step that runs now, the only card of the conversation.
func (a *App) liveCard(t *talk) {
	live := ui.NewMemo(func() liveStep {
		a.on()
		return a.liveStep(t)
	})
	column(s.Radius(20), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Padding(14, 16), s.Gap(12), s.MarginY(4)).Children(func() {
		row(s.Gap(10), s.MinHeight(24)).Children(func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Work))
			txt(func() string { return live.Get().words }, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(2))
			ui.Show(func() bool { return live.Get().since > 0 }, func() {
				txt(func() string {
					a.clock.Get()
					return Age(a.now(), live.Get().since, true)
				}, font.Small, tone.Text3).Style(s.NoShrink(true), s.FontFeatures("cv11, ss01, tnum"))
			})
		})
		ui.DynamicOn(live.Get, func(l liveStep) {
			if l.command != "" {
				mono(l.command, font.Command, tone.Text2).Style(s.Padding(10, 12), s.Radius(12), s.Background(tone.Well), s.MaxLines(liveLines)).Selectable()
				return
			}
			blocks := t.conv.Blocks()
			if l.id == "" || len(blocks) == 0 {
				return
			}
			if st := blocks[len(blocks)-1].Running(); st != nil && st.Diff != nil && len(st.Diff.Hunks) > 0 {
				column(s.Radius(12), s.Background(tone.Well), s.Overflow(s.Clip), s.PaddingTop(10)).Children(func() { diffLines(st.Diff, liveLines) })
			}
		})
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

func (t *talk) plan() planNow {
	todos := t.todos()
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

func (p planNow) count() string {
	n := p.done
	if p.now >= 0 {
		n = p.now + 1
	}
	return itoa(n) + " of " + itoa(p.all)
}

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
			column(s.Margin(0, 0, 8, 0), s.Radius(18), s.Background(tone.Fill), s.Overflow(s.Clip)).Children(func() {
				tap(func() string { p := plan.Get(); return "Plan, " + p.count() + ", " + p.words }, func() { a.change(func() { t.open[key] = !t.open[key] }) }).Expanded(open).
					Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Gap(9), s.Padding(10, 14, 12, 16)).Children(func() {
					row(s.Gap(10)).Children(func() {
						txt(func() string { return plan.Get().count() }, font.Line, tone.Text2).Style(s.NoShrink(true), s.FontFeatures("cv11, ss01, tnum"))
						line(func() string { return plan.Get().words }, appui.Font{Size: 15, Line: 20, Weight: 500}, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
						chevron(open)
					})
					ui.DynamicOn(func() uint64 { return plan.Get().sig }, func(uint64) { planBar(t.todos()) })
				})
				ui.Show(open, func() {
					ui.ScrollView().Style(s.MaxHeight(260), columnStyle).Children(func() {
						ui.DynamicOn(func() uint64 { return plan.Get().sig }, func(uint64) { planSteps(t.todos()) })
					})
				})
			})
		})
	})
}

func planBar(todos []transcriptview.Todo) {
	gap := float32(4)
	if len(todos) > 20 {
		gap = 1
	}
	row(s.Gap(gap), s.Height(4)).Children(func() {
		for _, td := range todos {
			clr := tone.Fill2
			switch td.Status {
			case "completed":
				clr = tone.Ok
			case "in_progress":
				clr = tone.Work
			}
			ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(4), s.Radius(2), s.Background(clr))
		}
	})
}

func planSteps(todos []transcriptview.Todo) {
	column(s.Padding(4, 16, 14, 16), s.Gap(10)).Children(func() {
		for _, td := range todos {
			row(s.Gap(10), s.Align(s.Start)).Children(func() {
				clr := tone.Text
				ui.Box().Style(s.Width(18), s.Height(21), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					switch td.Status {
					case "completed":
						clr = tone.Text3
						Icon("check", 16, tone.Ok)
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
