package phone

import "time"

// Feel is what the hand feels when something happens. A long press has its own,
// which MyGo plays, and so has a pull to refresh. Nothing plays on scroll.
type Feel int

// The feels of the app.
const (
	// FeelStep is a light tick: a tab, a switch, a choice, one step of a size.
	FeelStep Feel = iota
	// FeelDone and FeelWrong are the end of an action that took a while.
	FeelDone
	FeelWrong
)

// feelGap is the least time between two feels, so that one touch never gives
// two.
const feelGap = 80 * time.Millisecond

// feel plays f, unless the person turned haptics off. Call it on the main
// thread.
func (a *App) feel(f Feel) {
	now := a.now()
	if a.Hooks.Feel == nil || a.Settings().NoHaptics || f == FeelStep && now.Sub(a.felt) < feelGap && now.Sub(a.felt) > 0 {
		return
	}
	a.felt = now
	a.Hooks.Feel(f)
}
