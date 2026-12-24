package phone

// homeProjects is the view with a card for each project.
func (a *App) homeProjects() {
	a.homePage(fixed("Projects"), a.questionWords, nil, func() {
		a.homeQuestions("Needs you")
		a.homeNotices()
	})
}
