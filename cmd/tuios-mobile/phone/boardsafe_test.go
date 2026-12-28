package phone_test

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestBoardFilterEnds: the last card of the chosen project goes, and the board
// shows the others.
func TestBoardFilterEnds(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := theBoard(t, d, func(b *phonetest.Backend) {
				b.Tasks = map[string][]dc.Task{"devbox": {
					{ID: "t1", Session: "web", Title: "Add a dark mode", Stage: dc.StageTodo},
					{ID: "t2", Session: "api", Title: "Count the retries", Stage: dc.StageTodo},
				}}
			})
			r.shows("Add a dark mode")
			if d.name == "phone" {
				r.tap("Show: All")
			}
			r.tap("api")
			r.hides("Add a dark mode")
			r.b.Change(func() { r.b.Tasks["devbox"] = r.b.Tasks["devbox"][:1] })
			r.b.ChangeTask("devbox", "t1", func(*dc.Task) {})
			r.a.Redraw()
			r.shows("Add a dark mode")
		})
	}
}

// TestAddACardNeedsAProject: without a project the sheet of a new card leads to
// one, and the text stays.
func TestAddACardNeedsAProject(t *testing.T) {
	const field = "What do you want done?"
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.Tasks = map[string][]dc.Task{}
		b.Machines = b.Machines[:1]
		b.Machines[0].State = appui.State{Up: true, Sessions: []dc.SessionRow{}}
	})
	r.tap("Add a card")
	r.write(field, "Count the retries")
	r.sees("devbox has no project yet.")
	r.tap("New project")
	r.sees("New project on devbox")
	r.b.Change(func() {
		r.b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "web", ID: "s1", Cwd: "/home/me/src/web"}}
	})
	r.back()
	r.a.Redraw()
	r.settle()
	r.sees("Count the retries")
	r.tap("Add")
	r.until("the card is added", func() bool { return r.did("add-task") })
}

func TestAddACardWhileNoMachineAnswers(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0] = phonetest.Down(b.Machines[0])
	})
	r.hides("No cards yet")
	r.sees("No machine answers now")
	r.tap("Try again")
	if !slices.Contains(r.b.Calls(), "retry devbox") {
		t.Errorf("calls %q", r.b.Calls())
	}
}

// TestBoardWithoutAMachine: with no machine the board leads to the first one.
func TestBoardWithoutAMachine(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) { b.Machines = nil })
	r.hides("No cards yet")
	r.tap("Add a machine")
	r.sees("Add a machine")
}

// TestCardThatGoesAwayClosesItsSheet: another device deletes the card that is
// open here.
func TestCardThatGoesAwayClosesItsSheet(t *testing.T) {
	r := theBoard(t, aPhone)
	r.in("To do", "Add a dark mode to the settings page")
	r.tap("More for Add a dark mode to the settings page")
	r.sees("Delete the card")
	r.b.Change(func() { r.b.Tasks["devbox"] = r.b.Tasks["devbox"][1:] })
	r.b.ChangeTask("devbox", "t2", func(*dc.Task) {})
	r.a.Redraw()
	r.shows("Another device deleted this card.")
	r.hides("Delete the card")
}
