package phone

import "github.com/Gaurav-Gosain/tuios/internal/appui"

// What the tests outside the package reach.

func (a *App) May(machine string, rights ...string) bool       { return a.may(machine, rights...) }
func (a *App) AskSure(title, note, ok string, run func())      { a.askSure(title, note, ok, run) }
func (a *App) AskName(title, ok, value string, f func(string)) { a.askName(title, ok, value, f) }
func (a *App) Offer(machine, right string) {
	a.offerAccess(machine, appui.Grant{Missing: []string{right}})
}
