package phone

import "slices"

// homeAsk is the view with the text box for new work.
func (a *App) homeAsk() {
	a.homePage(fixed("What do you need done?"), nil, nil, func() {
		a.homeQuestions("Needs you")
		a.homeAgents("Your agents", func(b Inbox) []Row { return slices.Concat(b.Working, b.Failed, b.Done, b.Snoozed) })
		a.homeNotices()
	})
}
