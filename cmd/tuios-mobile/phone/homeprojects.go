package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// homeProjects is the view with a card for each project. The count of the
// questions stays over the tabs and leads to them.
func (a *App) homeProjects() {
	open := ui.NewSignal(false)
	to := func(r Route) { a.Open(r, a.isWide()) }
	a.homePage(fixed("Projects"), nil, func() { a.questionsPill(open) }, func() {
		a.projectList(func() bool { return false }, func() bool { return !a.wide() }, to)
		a.homeNotices()
	})
	a.sheet(open, "Questions", 0.62, func() {
		rows := ui.NewMemoFunc(func() []entry { return a.entries(questions(a.inbox.Get())) }, equalEntries)
		card(func() {
			ui.For(rows, func(e entry) string { return e.key }, func(e entry) {
				ui.Show(func() bool { es := rows.Get(); return len(es) > 0 && es[0].key != e.key }, func() { hairline(16) })
				a.projectAgent(e, func(r Route) {
					open.Set(false)
					to(r)
				})
			})
		})
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { txt("No questions", font.Body, tone.Text2) })
	})
}

func (a *App) questionsPill(open *ui.Signal[bool]) {
	ui.Show(func() bool { return len(questions(a.inbox.Get())) > 0 }, func() {
		tap(a.questionWords, func() {
			if q := questions(a.inbox.Peek()); len(q) == 1 {
				a.Open(routeOf(q[0]), a.isWide())
				return
			}
			open.Set(true)
		}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.MinHeight(48), s.MarginTop(8), s.MarginBottom(8), s.Padding(10, 20), s.Radius(24), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Children(func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
			txt(a.questionWords, font.Button, tone.Text)
			Icon("chevron-right", 18, tone.Text3)
		})
	})
}
