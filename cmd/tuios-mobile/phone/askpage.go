package phone

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	askShort   = 560
	askTiny    = 330
	askWidth   = 720
	leastLines = 3
	askGaps    = 32 + 16 + 16 + 24
	fromLead   = 1

	longRunes, longLines = 600, 12
	stepsBefore          = 3
	noteRunes            = 400
)

func (a *App) itemRow(to Route) (Row, bool) {
	b := BuildInbox(a.snap.Machines, "")
	for _, list := range [][]Row{questions(b), b.Failed, b.Snoozed, b.Done, b.Ready, b.Working, b.Notices} {
		for _, r := range list {
			if r.Machine != to.Machine {
				continue
			}
			if to.Label != "" && r.Item != nil && r.Item.ID == to.Label || to.Label == "" && r.Item == nil && r.Session() == to.Session && r.Window() == to.Window && r.State == dc.AgentErrored {
				return r, true
			}
		}
	}
	if m := a.machineOf(to.Machine); m != nil && to.Label != "" {
		if i := slices.IndexFunc(m.State.Items, func(it dc.AttentionItem) bool { return it.ID == to.Label }); i >= 0 {
			it := m.State.Items[i]
			return withAgent(*m, Row{Machine: m.Name, Item: &it}), true
		}
	}
	return Row{}, false
}

func (a *App) itemPage(to Route) {
	last := Row{Machine: to.Machine, Agent: &dc.Agent{Name: to.Title, Session: to.Session, Window: to.Window, Harness: to.Harness}}
	q := a.asked(func() rowNow {
		a.on()
		if r, ok := a.itemRow(to); ok {
			last = r
			return rowNow{r, true}
		}
		m := a.machineOf(to.Machine)
		return rowNow{last, last.Item != nil && (m == nil || !m.Up() || !m.State.Fresh())}
	})
	q.worker, q.page = to.N == fromLead, true
	q.reads()
	leave := func() { a.leaveItem(to) }
	a.closes(to, q)
	c := ui.Current()
	if at, over := a.peekTop(); over && at.Kind == routeItem {
		c.Post(func() { a.note.Set(notice{}) })
	}
	size, safe := c.Size(), c.SafeArea()
	under := func(h float32) bool { return size.Get().Height-safe.Get().Bottom < h*a.scale() }
	short := func() bool { return under(askShort) }
	tiny := func() bool { return under(askTiny) }
	list, title, risk := ui.NewSignal(ui.Size{}), ui.NewSignal(float32(0)), ui.NewSignal(float32(0))
	body, feet, below := ui.NewSignal(float32(0)), ui.NewSignal(float32(0)), ui.NewSignal(float32(0))
	fits := func() bool {
		return a.wide() && body.Get() > 0 && feet.Get() > 0 && title.Get()+body.Get()+feet.Get()+askGaps <= list.Get().Height+below.Get()
	}
	near := a.steady(q.writes.Get, func() bool {
		inline := a.wide() || isChoice(q.row().Item) || short() && a.scale() >= hugeText
		return tiny() || inline && !q.long() || fits()
	})
	nearTail := a.steady(q.writes.Get, func() bool { return short() || a.wide() && near() })
	roomy := func() bool { return near() || !a.keyboardUp() || !short() }
	words, crowded := textSize(font.Command), ui.NewSignal(false)
	least := func() float32 { return title.Get() + 40 + leastLines*words()*font.Command.Line/font.Command.Size }
	harms := func() bool {
		a.on()
		r := q.row()
		return r.Item != nil && len(riskWords(r.Item, a.askOf(r.Row))) > 0
	}
	tight := func() bool {
		switch {
		case q.writes.Get() || a.keyboardUp() || q.read.saw.Get() || list.Get().Width == 0:
			return crowded.Get()
		case near() || !harms() || risk.Get() == 0:
			return false
		case crowded.Get():
			return list.Get().Height-risk.Get()-12 < least()
		}
		return list.Get().Height < least()
	}
	type fit struct {
		room  ui.Size
		scale float32
		sig   string
		tight bool
	}
	left := false
	ui.Watch(func() fit {
		a.on()
		return fit{size.Get(), a.scale(), askSig(q.row().Row), tight()}
	}, func(v, was fit) {
		if v.room != was.room || v.scale != was.scale || v.sig != was.sig {
			left = false
		}
		if !v.tight {
			if left {
				return
			}
			left = crowded.Peek()
		}
		crowded.Set(v.tight)
	})
	again := func() {
		ui.DynamicOn(func() bool { return !near() && crowded.Get() && harms() && q.confirms() }, func(on bool) {
			if !on {
				return
			}
			most := max(list.Peek().Height-2*touch, 2*touch)
			veiled(a.pageTone, func(at *ui.ScrollState) {
				ui.ScrollView().TrackScroll(at).Style(columnStyle, s.MaxHeight(most)).Children(func() {
					r := ui.Untrack(q.row)
					riskBox(riskWords(r.Item, a.askOf(r.Row)))
				})
			})
		})
	}
	risks := func() { tallOf(column().Children(q.risks), risk) }
	ui.Watch(func() string {
		a.on()
		if !near() {
			return fmt.Sprint("foot", crowded.Get())
		}
		return fmt.Sprint(a.askOf(q.row().Row).loaded)
	}, func(string, string) { q.hold() })
	answers := func() {
		var in ui.Element
		in = column(s.Gap(12))
		in.Children(func() {
			ui.DynamicOn(func() bool { return waitsForAnswer(q.row().Item) }, func(waits bool) {
				if waits {
					ui.Show(func() bool { return harms() && roomy() && (near() || !crowded.Get()) }, risks)
					again()
					q.sawAll()
					q.says()
					ui.Show(roomy, func() { q.show(func() float32 { return in.Size().Get().Width }) })
					return
				}
				ui.Show(roomy, func() { a.itemFoot(ui.Untrack(q.row).Row, leave) })
			})
		})
	}

	a.itemHead(to, q)
	page := veiled(a.pageTone, func(at *ui.ScrollState) {
		q.fromTop(at)
		ui.ScrollView().TrackScroll(at).Style(s.Grow(1), s.Basis(0), columnStyle).KeyboardDismiss().Children(func() {
			column(s.Padding(func() s.Edges {
				top := float32(8)
				if a.wide() && !short() {
					top = 32
				}
				return s.Edges{Top: top, Right: margin, Bottom: 24, Left: margin}
			}), s.Gap(16), s.Width(s.Fill), s.MaxWidth(askWidth), s.AlignSelf(s.Center)).Children(func() {
				tallOf(column().Children(func() {
					ui.DynamicOn(func() bool { return a.scale() >= hugeText || size.Get().Height < overRoom }, func(small bool) {
						as := font.Sheet
						if small {
							as = font.Name
						}
						txt(q.title, as, tone.Text).Role(ui.RoleHeading)
					})
				}), title)
				ui.Show(func() bool { a.on(); return a.noteAt(q.row().Row) != "" }, func() {
					txt(func() string { a.on(); return a.noteAt(q.row().Row) }, font.Line, tone.Text2)
				})
				tallOf(column().Children(func() { q.detail(16) }), body)
				ui.Show(func() bool { return harms() && !near() && crowded.Get() }, risks)
				ui.Show(near, answers)
				ui.Show(nearTail, func() { a.itemTail(q, func() bool { return true }, leave) })
				a.beforeThis(q)
			})
		})
	}).Style(s.Grow(1), s.Basis(0))
	ui.Watch(page.Size().Get, func(v, _ ui.Size) { list.Set(v) })
	foot := column(s.NoShrink(true), s.Align(s.Center))
	ui.Watch(foot.Size().Get, func(v, _ ui.Size) {
		below.Set(v.Height)
		if !ui.Untrack(near) {
			feet.Set(v.Height)
		}
	})
	foot.Children(func() {
		ui.Show(func() bool { return !near() || !nearTail() }, func() {
			column(s.Padding(12, margin, 12, margin), s.Gap(12), s.Width(s.Fill), s.MaxWidth(askWidth)).Children(func() {
				ui.Show(func() bool { return !near() }, answers)
				ui.Show(func() bool { return !nearTail() }, func() { a.itemTail(q, roomy, leave) })
			})
		})
	})
	a.footed(foot)
}

func tallOf(el ui.Element, to *ui.Signal[float32]) {
	size := el.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
		if h > 0 {
			to.Set(h)
		}
	})
}

func (a *App) itemTail(q *asked, roomy func() bool, leave func()) {
	column(s.Gap(16)).Children(func() { q.reply(leave) })
	ui.Show(roomy, func() { a.itemDeeds(q, leave) })
}

func (a *App) itemDeeds(q *asked, leave func()) {
	ui.DynamicOn(func() string {
		r := q.row()
		if r.Item == nil || !r.ok {
			return ""
		}
		return strings.Join([]string{r.Item.ID, r.Item.Kind, r.Item.RequestID, itoa(int(r.Item.SnoozedUntil))}, "\x00")
	}, func(k string) {
		if k != "" {
			a.itemActions(ui.Untrack(q.row).Row, leave)
		}
	})
}

func (a *App) itemHead(to Route, q *asked) {
	who := func() string { return q.row().Name() }
	where := func() string {
		r := q.row()
		parts := []string{placeOf(r.Row)}
		a.clock.Get()
		if age := Age(a.now(), r.Since, false); age != "" {
			parts = append(parts, age)
		}
		return strings.Join(parts, " · ")
	}
	small := func() bool {
		return !q.worker && a.scale() >= hugeText && fewLetters(a.width(), a.scale()) && !a.keyboardUp()
	}
	row(s.Gap(4), s.MinHeight(64), s.NoShrink(true), s.Padding(6, 8, 6, 8), s.Wrap(small)).Children(func() {
		ui.Show(func() bool { return !a.hasList() }, func() {
			tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("chevron-left", 22, tone.Text)
			})
		}, func() { ui.Box().Style(s.Width(margin - 8)) })
		row(s.Gap(12), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(func() headTile { r := q.row(); return headTile{r.Harness(), lampOf(r.Row), a.pageTone()} }, func(h headTile) { tile(h.harness, 32, h.state, h.under).Style(a.arrives(to, headIcon)) })
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				name := txt(who, font.Header, tone.Text).Role(ui.RoleHeading).Style(a.arrives(to, headName), s.SingleLine(true)).TruncateMiddle()
				normal, compact := textSize(font.Header), textSize(font.Line)
				name.Style(s.FontSize(func() float32 {
					if small() {
						return compact()
					}
					return normal()
				}))
				if q.worker {
					name.Style(s.SingleLine(false))
				}
				ui.Show(func() bool { return !small() }, func() {
					txt(where, font.Line, tone.Text2).Style(s.SingleLine(!q.worker), tabular)
				})
			})
		})
		ui.Show(func() bool { r := q.row(); return r.Window() != "" && (r.Item == nil || r.Item.Host == "") }, func() {
			a.menu("More for "+ui.Untrack(who), s.Of(s.Size(s.Px(48)), s.Radius(controlRadius), s.Align(s.Center), s.Justify(s.Center)), func() []choice {
				r := ui.Untrack(q.row).Row
				var out []choice
				if r.Harness() != "" {
					out = append(out, choice{icon: "message-square", label: "Open the conversation", run: func() { a.Open(pageOf(routeTalk, r), a.isWide()) }})
				}
				out = append(out, choice{icon: "terminal", label: "Open the terminal", run: func() { a.Open(pageOf(routePane, r), a.isWide()) }})
				return append(out, a.agentChoices(pageOf(routeTalk, r))...)
			})
		})
		ui.Show(small, func() {
			txt(where, font.Small, tone.Text2).Style(s.Basis(s.Percent(100)), s.TextAlign(s.Center), s.MaxLines(2), tabular)
		})
	})
}

type headTile struct {
	harness string
	state   lamp
	under   s.Color
}

func (a *App) beforeThis(q *asked) {
	r := ui.Untrack(q.row).Row
	if r.Harness() == "" || r.Window() == "" || !waitsForAnswer(r.Item) || r.Item.Host != "" {
		return
	}
	t := a.talkOf(pageOf(routeTalk, r))
	a.followTalk(t)
	ui.DynamicOn(func() int {
		a.on()
		if t.saved {
			return 0
		}
		return t.takes
	}, func(n int) {
		if n == 0 {
			return
		}
		note, steps := lastWork(t.conv.Blocks())
		if oneLine(note, noteRunes) == oneLine(ui.Untrack(q.title), noteRunes) {
			note = ""
		}
		if note == "" && len(steps) == 0 {
			return
		}
		column(s.PaddingTop(8)).Children(func() {
			ui.Box().Style(s.Height(1), s.Background(tone.Line2), s.MarginBottom(16))
			txt("Before this", font.Section, tone.Text2).Role(ui.RoleHeading).Style(s.PaddingBottom(8))
			if note != "" {
				ui.DynamicOn(a.scale, func(float32) { a.prose(note) })
			}
			for i := range steps {
				at := &talkRow{steps: steps[i : i+1]}
				x := turn{key: "step-" + steps[i].ID}
				ui.Row().Style(foldStyle, s.Align(s.Start), s.PaddingY(8)).Children(func() {
					a.stepLine(x, at, faceOfStep(x, at), func() bool { return false })
				})
			}
			tap("Open the conversation", func() { a.Open(pageOf(routeTalk, ui.Untrack(q.row).Row), a.isWide()) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.AlignSelf(s.Start), s.Radius(12), s.PaddingRight(8)).Children(func() {
				txt("Open the conversation", font.Line, tone.Text).Style(s.FontWeight(500))
				Icon("chevron-right", 18, tone.Text2)
			})
		})
	})
}

func lastWork(blocks []appui.Block) (note string, steps []appui.Step) {
	for i := len(blocks) - 1; i >= 0; i-- {
		b := &blocks[i]
		if b.Kind == appui.BlockPrompt || b.Kind == appui.BlockNote {
			break
		}
		if b.Kind == appui.BlockProse && note == "" {
			note = shortNote(b.Entry.Text)
		}
		for j := len(b.Steps) - 1; j >= 0 && len(steps) < stepsBefore; j-- {
			if st := b.Steps[j]; st.Kind != transcriptview.KindThinking && st.Status != transcriptview.StatusRunning {
				steps = append(steps, st)
			}
		}
	}
	slices.Reverse(steps)
	return note, steps
}

func shortNote(text string) string {
	text = strings.TrimSpace(text)
	if len([]rune(text)) <= noteRunes {
		return text
	}
	if i := strings.LastIndex(text, "\n\n"); i >= 0 {
		text = strings.TrimSpace(text[i:])
	}
	if len([]rune(text)) > noteRunes {
		return oneLine(text, noteRunes)
	}
	return text
}

func (a *App) closes(to Route, q *asked) {
	c := ui.Current()
	ui.Watch(func() bool {
		a.on()
		return !q.row().ok
	}, func(gone, _ bool) {
		if !gone {
			return
		}
		r := ui.Untrack(q.row).Row
		c.Post(func() {
			if top, ok := a.peekTop(); !ok || a.path(top) != a.path(to) {
				return
			}
			if v := a.asks[r.Key()]; r.Item == nil || Alerts(r.Item) && (v == nil || v.done == "" && v.flying == "") {
				a.say("This question is closed.", nil)
			}
			a.leaveItem(to)
		})
	})
	ui.Watch(func() bool {
		a.on()
		r := q.row()
		return r.Item != nil && a.askOf(r.Row).done != ""
	}, func(done, _ bool) {
		if done {
			c.Post(func() { a.leaveItem(to) })
		}
	})
}

func (a *App) leaveItem(to Route) {
	if top, ok := a.peekTop(); !ok || a.path(top) != a.path(to) {
		return
	}
	if ui.Untrack(a.hasList) && a.tab.Peek() == TabHome {
		for _, r := range questions(a.inbox.Peek()) {
			if waitsForAnswer(r.Item) && (r.Machine != to.Machine || r.Item.ID != to.Label) {
				a.Open(routeOf(r), true)
				return
			}
		}
	}
	a.back()
}

func (a *App) footed(el ui.Element) {
	size := el.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { a.foot.Set(h) })
	ui.OnCleanup(func() { a.foot.Set(0) })
}

func askWords(r Row, about string) (asks, words string, code bool) {
	switch {
	case r.Item == nil:
	case isPlan(r.Item):
		return "Approve this plan?", strings.TrimSpace(r.Item.Summary), false
	case r.Item.Kind == dc.AttentionApproval:
		asks, words = Decision(r.Item)
		return asks, words, true
	}
	return "", about, false
}

func (a *App) firstAsk() *ui.Memo[string] {
	now := ""
	return ui.NewMemo(func() string {
		first := ""
		for _, r := range questions(a.inbox.Get()) {
			if !waitsForAnswer(r.Item) {
				continue
			}
			if r.Key() == now {
				return now
			}
			if first == "" {
				first = r.Key()
			}
		}
		now = first
		return now
	})
}

func quickly(r Row) bool { return appui.Answerable(r.Item) && !reviewFirst(r.Item) }

func (a *App) askedAt(key string) *asked {
	var last Row
	return a.asked(func() rowNow {
		for _, r := range questions(a.inbox.Get()) {
			if r.Key() == key {
				last = r
				return rowNow{r, true}
			}
		}
		return rowNow{last, false}
	})
}

func (a *App) askCard(key string, main func() bool, still ui.Reader[bool]) {
	q := a.askedAt(key)
	open := func() {
		if r := ui.Untrack(q.row); r.Item != nil {
			a.opensHead(a.questionRoute(r.Row))
		}
	}
	about := func(code bool) func() string {
		return func() string {
			if asks, words, is := askWords(q.row().Row, ""); asks != "" && is == code {
				return words
			}
			return ""
		}
	}
	command, plan := about(true), about(false)
	words := func() string {
		r := q.row()
		return r.Name() + ", " + placeOf(r.Row) + ", " + q.title() + " " + command() + plan()
	}
	huge := func() bool { return a.scale() >= hugeText }
	el := card(func() {
		tap(words, open).Style(columnStyle, s.Radius(appui.CardRadius), s.Dynamic(func() s.Attr {
			if huge() {
				return s.Of(s.Gap(10), s.Padding(14, 16, 12, 16))
			}
			return s.Of(s.Gap(12), s.Padding(12, 16, 14, 16))
		})).Children(func() {
			to := ui.Untrack(func() Route { return routeOf(q.row().Row) })
			row(s.Gap(12), s.Padding(12, 16), s.Margin(-12, -16, 0, -16), s.Background(func() s.Color {
				if main() {
					return tone.Need.Alpha(0.09)
				}
				return tone.Fill
			})).Children(func() {
				ui.DynamicOn(func() string { return q.row().Harness() }, func(h string) {
					ui.Show(huge, func() { tile(h, 28, lampNeed, tone.Raised).Style(a.goes(to, headIcon)) }, func() { tile(h, homeTile, lampNeed, tone.Raised).Style(a.goes(to, headIcon)) })
				})
				column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					line(func() string { return q.row().Name() }, font.Name, tone.Text).Style(a.goes(to, headName)).TruncateMiddle()
					line(func() string { return placeOf(q.row().Row) }, font.Line, tone.Text3)
				})
				a.age(func() int64 { return q.row().Since })
			})
			ui.Show(func() bool { asks, _, _ := askWords(q.row().Row, ""); return asks != "" }, func() {
				normal, small := textSize(font.Card), textSize(font.Header)
				q.read.must(txt(q.title, font.Card, tone.Text).Style(s.FontSize(func() float32 {
					if huge() && fewLetters(a.width(), a.scale()) {
						return small()
					}
					return normal()
				})))
			}, func() {
				q.read.must(txt(q.title, font.Header, tone.Text).Style(s.MaxLines(6)))
			})
			ui.Show(func() bool { return command() != "" }, func() {
				column(s.Padding(12, 16), s.Radius(controlRadius), s.Background(tone.Ground)).Children(func() {
					ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(10), s.Bottom(10), s.Width(3), s.Radius(2), s.Background(tone.Accent))
					q.command(command)
				})
			})
			ui.Show(func() bool { return plan() != "" }, func() {
				txt(plan, font.Line, tone.Text2).Style(s.MaxLines(cardLines))
			})
		})
		column(s.Gap(12), s.Padding(func() s.Edges {
			if huge() {
				return s.Edges{Right: 16, Bottom: 16, Left: 16}
			}
			return s.Edges{Right: 16, Bottom: 16, Left: 16}
		})).Children(func() {
			q.says()
			a.cardAnswers(q, main, still, open)
		})
	}).Style(s.NoShrink(true), ui.Animate(&ui.Transition{Animation: answerTime, Opacity: true}), s.Exit(s.Opacity(0), s.Collapse(true)))
	a.lights(el, ui.Untrack(func() string {
		r := q.row()
		if r.Item == nil {
			return ""
		}
		return seenKey(r.Machine, r.Item.ID)
	}))
}

type cardPlan struct {
	mark, first string
	allow, both bool
	main        bool
	options     string
	always      string
}

const (
	cardOptions = 3
	optionRunes = 44
)

func (a *App) shortOptions(r Row) []string {
	if !isAsk(r.Item) || len(r.Item.Options) > cardOptions || a.scale() >= hugeText {
		return nil
	}
	for _, o := range r.Item.Options {
		if len([]rune(o)) > optionRunes {
			return nil
		}
	}
	return r.Item.Options
}

func (a *App) cardAnswers(q *asked, main func() bool, still ui.Reader[bool], open func()) {
	plan := func() cardPlan {
		a.on()
		r := q.row()
		if r.Item == nil {
			return cardPlan{}
		}
		p := cardPlan{mark: a.askOf(r.Row).mark(), first: "Review", main: main()}
		if r.Item.Kind == dc.AttentionQuestion || r.Item.Kind == dc.AttentionAsk {
			p.first = "Answer"
		}
		p.allow = a.connected(r.Machine) && len(a.grantOf(r.Machine, "respond").Missing) > 0
		p.both = appui.Answerable(r.Item)
		if quickly(r.Row) && !p.allow && !q.partly(r.Row) {
			p.first = "Allow once"
			for _, b := range a.askButtons(r.Row, a.askOf(r.Row)) {
				if b.id == "always" && a.scale() < hugeText {
					p.always = b.label
				}
			}
		}
		if !p.allow {
			p.options = strings.Join(a.shortOptions(r.Row), "\n")
		}
		return p
	}
	answer := func(id, mark string) func() {
		return func() {
			if ui.Untrack(still.Get) {
				q.press(id, mark)
			}
		}
	}
	ui.DynamicOn(plan, func(p cardPlan) {
		off := func() bool {
			a.on()
			r := q.row()
			v := a.askOf(r.Row)
			return !a.connected(r.Machine) || v.flying != "" || v.done != ""
		}
		label := func(id, words string) func() string {
			return func() string {
				a.on()
				if a.askOf(q.row().Row).flying == id {
					return "Sending"
				}
				return words
			}
		}
		paired := func() bool {
			return p.both && !p.allow && p.always == "" && a.scale() >= hugeText && a.width() >= 320 && fewLetters(a.width(), a.scale())
		}
		wide := func(words string) s.Attr {
			return s.Of(s.Grow(1), s.Basis(func() s.Length {
				if paired() {
					return s.Px(0)
				}
				return s.Px(a.pill(words))
			}), s.When(paired, s.Padding(8, 6)))
		}
		first := func(k look) {
			if p.first == "Allow once" {
				q.read.allow = button(label("once", p.first), k, answer("once", p.mark)).Disabled(off).Style(wide(p.first))
				return
			}
			button(p.first, k, func() {
				r := ui.Untrack(q.row)
				if !r.ok || !asksInPane(r.Item) || !isChoice(r.Item) {
					open()
					return
				}
				v := a.askOf(r.Row)
				open()
				a.change(func() { a.focusAsk = v })
			}).Style(wide(p.first))
		}
		act := lookPlain
		if p.main {
			act = lookMain
		}
		if p.options != "" {
			column(s.Gap(8)).Children(func() {
				for i, o := range strings.Split(p.options, "\n") {
					id := "ask-" + itoa(i)
					option(itoa(i+1), label(id, o), answer(id, p.mark)).Disabled(off)
				}
			})
			return
		}
		row(s.Gap(10), s.Wrap(true), s.WrapReverse(p.allow || p.both), s.When(paired, s.Align(s.Stretch))).Children(func() {
			switch {
			case p.allow:
				button(howToAllow, lookPlain, func() { a.may(ui.Untrack(q.row).Machine, "respond") }).Style(wide(howToAllow))
				first(act)
			case p.both:
				if p.always != "" {
					menuOf("ellipsis", "More answers", func(m *ui.Menu) {
						var c menuPage
						c.add(menuRow{icon: "square-check", name: p.always, off: ui.Untrack(off), run: answer("always", p.mark)})
						c.add(menuRow{icon: "circle-alert", name: "Open the question", run: open})
						c.menu(m)
					}).Style(s.Size(s.Px(52)), s.NoShrink(true), s.Background(tone.Fill))
				}
				button(label("deny", "Reject"), lookPlain, answer("deny", p.mark)).Disabled(off).Style(wide("Reject"))
				first(act)
			default:
				first(lookPlain)
			}
		})
	})
}

func (a *App) still(rows func() string) ui.Reader[bool] {
	still := ui.NewSignal(true)
	n := 0
	ui.Watch(rows, func(now, was string) {
		if was == "" || strings.HasPrefix(now, was) || strings.HasPrefix(was, now) {
			return
		}
		n++
		mine := n
		still.Set(false)
		a.after(askSettle, func() {
			if mine == n {
				still.Set(true)
			}
		})
	})
	return still
}

func (a *App) askCards(keys *ui.Memo[[]string]) {
	still := a.still(func() string { return strings.Join(keys.Get(), "\n") })
	column(s.Gap(14), s.PaddingTop(12)).Children(func() {
		ui.For(keys, func(k string) string { return k }, func(k string) {
			a.askCard(k, func() bool { all := keys.Get(); return len(all) > 0 && all[0] == k }, still)
		})
	})
}
