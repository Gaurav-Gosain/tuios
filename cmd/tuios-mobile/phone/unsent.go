package phone

import (
	"crypto/rand"
	"time"
)

const keptUnsent = "unsent"

func (a *App) loadUnsent() {
	a.out = &outbox{}
	a.sends = sends{after: map[string]time.Time{}, texts: map[queuedKey]queuedText{}}
	if a.Hooks.Keep != nil {
		a.out.keep = func(data []byte) error { return a.Hooks.Keep(keptUnsent, data) }
	}
	if a.Hooks.Kept != nil {
		a.out.load(a.Hooks.Kept(keptUnsent))
	}
	if a.Hooks.Files != nil {
		var kept []string
		for _, u := range a.out.records() {
			for _, f := range takenOf(u.Files) {
				kept = append(kept, f.Path)
			}
		}
		a.Hooks.Files.KeepOnly(kept)
	}
}

// KeepUnsent keeps a message that something outside the screens could not
// send, such as a reply to a notification. Home shows it with why. It is safe
// on any goroutine.
func (a *App) KeepUnsent(r Row, text, why string) error {
	err := a.out.add(Unsent{ID: "phone-" + rand.Text(), Machine: r.Machine, Session: r.Session(), Window: r.Window(), Title: r.Name(), Harness: r.Harness(),
		Text: text, At: a.workerNow().UnixNano(), State: sendRefused, Why: why, Mail: r.Harness() == ""})
	a.redraw()
	return err
}
