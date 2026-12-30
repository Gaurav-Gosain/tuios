package phone_test

import "testing"

// TestSearchFindsThings: the search leads to an agent, a project and a machine
// by name, and lists them only for words.
func TestSearchFindsThings(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	r.tap("Search all actions")
	r.hides("Your agents")
	if err := r.Focus("Search"); err != nil {
		t.Fatal(err)
	}
	r.Type("auth-ref")
	r.settle()
	r.sees("Your agents")
	r.hides("Open the board")
	r.tap("auth-refresh")
	r.settle()
	r.hides("Your agents")
	r.sees("auth-refresh")
}

// TestMoreSaysHowThingsAre: the rows of More say what is there now, and the
// limits of the agents show on every device.
func TestMoreSaysHowThingsAre(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := theBoard(t, d)
			r.tap("More")
			r.settle()
			r.until("the limits show", func() bool { return r.HasText("Limits") && r.HasText("62% left") })
			r.hides("Cards to do and at work")
			r.sees("to do")
			r.sees("Nothing moves now")
		})
	}
}

func TestSearchByAgentState(t *testing.T) {
	r := open(t, aPhone)
	r.tap("Search")
	r.Type("at work api")
	r.settle()
	r.sees("billing-split")
	r.sees("At work · api · devbox")
	r.sees("4:12")
	r.hides("docs-sync")
	r.hides("flaky-tests")
	r.tap("Clear")
	r.sees("Open the board")
}

func TestSearchShowsEveryAgent(t *testing.T) {
	r := open(t, aPhone, manyAgents)
	r.tap("Search")
	r.Type("worker")
	r.settle()
	r.sees("Show all 20")
	r.tap("Show all 20")
	r.hides("Show all 20")
	for _, name := range []string{"worker-a", "worker-m", "worker-t"} {
		r.sees(name)
	}
	r.tap("worker-t")
	r.sees("Add a message")
}

func TestMoreKeepsWorkAboveMachines(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	row := r.starts("Board").UnclippedBounds
	for _, name := range []string{"Files", "Transfers"} {
		link := r.starts(name).UnclippedBounds
		if row.H < 44 || row.X+row.W > link.X || !level(row.Y, link.Y) || !level(row.H, link.H) {
			t.Fatalf("The work links overlap or have different heights. %v and %v", row, link)
		}
		row = link
	}
	machine := r.starts("devbox").UnclippedBounds
	if row.Y+row.H > machine.Y {
		t.Errorf("The work links cover the first machine. %v and %v", row, machine)
	}
	settings := r.starts("Settings").UnclippedBounds
	if settings.Y+settings.H > r.box("Home").Y {
		t.Errorf("The tabs cover Settings. %v", settings)
	}
}
