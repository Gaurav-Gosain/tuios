package phone

import (
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestBoardDraftKeepsTheChosenProject(t *testing.T) {
	h := (&keptFiles{}).hooks()
	r := newTalk(t, 0, 320, 568, h, func(b *talkBack) {
		b.m.State.Daemon = "started"
		b.m.State.Sessions = []dc.SessionRow{{Name: "docs", ID: "s1"}, {Name: "web", ID: "s2"}}
	})
	a := r.a
	a.writeCard()
	target := a.target(Route{Machine: readerAt.Machine, Session: "web"})
	a.change(func() { a.tasks.addTo = target })
	a.tasks.text.Set("Check the release notes")
	r.settle()
	a.tasks.adding.Set(false)
	a.writeCard()
	if a.tasks.addTo != target {
		t.Error("The board changed the project when the sheet opened again.")
	}
	a.SetAway(true)
	a.step()
	boot := New(r.b, h, Settings{})
	boot.writeCard()
	if boot.tasks.text.Peek() != "Check the release notes" || boot.tasks.addTo != target {
		t.Errorf("The board restored %q for %v.", boot.tasks.text.Peek(), boot.tasks.addTo)
	}
	r.b.set(func(m *Machine) { m.State.Daemon = "again" })
	boot.step()
	if _, ok := boot.cardGoesTo(); ok {
		t.Error("The board accepted a different run of the daemon.")
	}
}
