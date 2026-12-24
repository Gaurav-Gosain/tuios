package phone

import "github.com/Gaurav-Gosain/tuios/internal/appui"

// What the tests outside the package reach.

func (a *App) May(machine string, rights ...string) bool       { return a.may(machine, rights...) }
func (a *App) AskSure(title, note, ok string, run func())      { a.askSure(title, note, ok, run) }
func (a *App) AskName(title, ok, value string, f func(string)) { a.askName(title, ok, value, f) }
func (a *App) Offer(machine, right string) {
	a.offerAccess(machine, appui.Grant{Missing: []string{right}})
}

func (a *App) OpenMachine(name string) {
	a.Open(Route{Kind: routeMachine, Machine: name, Title: name}, false)
}

func (a *App) OpenSession(machine, name string) {
	a.Open(Route{Kind: routeSession, Machine: machine, Session: name, Title: name}, false)
}

func (a *App) TailnetWarning(m Machine) string { return a.tailnetWarning(m) }

func (a *App) OpenPair() { a.showPair() }

func NextName(name string) string                    { return nextName(name) }
func RenamedKey(was, now string) func(string) string { return renamedKey(was, now) }

// RoutePane is the kind of the page of a pane.
const RoutePane = routePane

func (a *App) Set(fn func(*Settings)) { a.setSettings(fn) }
