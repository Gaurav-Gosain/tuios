package phone

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) homeProjects() {
	open := ui.NewSignal(false)
	to := func(r Route) { a.Open(r, a.isWide()) }
	title := func() string {
		if a.width() < 360*a.scale() || a.hasList() && a.listWidth() < 360*a.scale() {
			return "Home"
		}
		return "Home · Projects"
	}
	a.homePage(title, nil, func() { a.questionsPill(open) }, func() {
		a.projectList(func() bool { return false }, nil, to)
		a.homeNotices()
	})
	a.sheet(open, "Questions", 0.62, func() {
		rows := ui.NewMemoFunc(func() []entry { return a.entries(a.openQuestions(a.inbox.Get())) }, equalEntries)
		first := ui.NewMemo(func() string {
			if es := rows.Get(); len(es) > 0 {
				return es[0].key
			}
			return ""
		})
		still := a.still(func() string {
			var keys []string
			for _, e := range rows.Get() {
				keys = append(keys, e.key)
			}
			return strings.Join(keys, "\n")
		})
		leave := func(r Route) {
			open.Set(false)
			to(r)
		}
		ui.For(rows, func(e entry) string { return e.key }, func(e entry) {
			card(func() {
				ui.Box().Style(s.Height(8), s.NoShrink(true))
				a.projectAgent(e, cardLines, leave)
				if !e.waits {
					return
				}
				q := a.askedAt(e.key)
				column(s.Gap(12), s.Padding(0, 20, 18, 20)).Children(func() {
					ui.Show(func() bool { return e.asks != "" && e.words != "" }, func() {
						if e.code {
							column(s.Padding(12, 16), s.Radius(controlRadius), s.Background(tone.Well)).Children(func() {
								q.command(fixed(e.words))
							})
							return
						}
						txt(e.words, font.Line, tone.Text2).Style(s.MaxLines(cardLines))
					})
					q.says()
					a.cardAnswers(q, func() bool { return first.Get() == e.key }, still, func() { leave(e.to) })
				})
			})
		})
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { txt("No questions", font.Body, tone.Text2) })
	})
}

func (a *App) openQuestions(b Inbox) []Row {
	a.on()
	var out []Row
	for _, r := range questions(b) {
		if !waitsForAnswer(r.Item) || r.Item.WithParentUntil != 0 || r.Item.Host != "" {
			continue
		}
		m := a.machineOf(r.Machine)
		if m == nil || !m.Up() || !m.State.Fresh() || m.State.AgentsDisabled {
			continue
		}
		if v := a.askOf(r); v.flying == "" && v.done == "" && a.mayAnswer(r, v) {
			out = append(out, r)
		}
	}
	return out
}

func (a *App) questionsPill(open *ui.Signal[bool]) {
	words := func() string { return questionCount(len(a.openQuestions(a.inbox.Get()))) }
	ui.Show(func() bool { return len(a.openQuestions(a.inbox.Get())) > 0 }, func() {
		tap(words, func() {
			if q := a.openQuestions(a.inbox.Peek()); len(q) == 1 {
				a.Open(routeOf(q[0]), a.isWide())
				return
			}
			open.Set(true)
		}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.MinHeight(48), s.MarginTop(8), s.MarginBottom(8), s.Padding(10, 20), s.Radius(20), raisedStyle).Children(func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
			txt(words, font.Button, tone.Text)
			Icon("chevron-right", 18, tone.Text3)
		})
	})
}
