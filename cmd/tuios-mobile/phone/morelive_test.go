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
			r.hides("Tasks to do and at work")
			r.sees("to do")
			r.sees("Nothing moves now")
		})
	}
}
