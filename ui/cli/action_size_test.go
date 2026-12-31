package cli

import (
	"bytes"
	"testing"

	"tuios.dev/tml"
)

func TestRunKeepsAnErrorForAnOversizedAnswer(t *testing.T) {
	r := start(t, `<tml version="1"><state>{"x":"old","x_error":"","x_running":true}</state><text>{state.x}</text></tml>`)
	a := r.app
	a.finishRun("/x", bytes.Repeat([]byte("x"), tml.PersonLimits().StateBytes), nil)
	a.apply()
	state := a.s.State()
	issue, _ := state["x_error"].(string)
	if state["x"] != "old" || issue == "" || state["x_running"] != false {
		t.Fatalf("The failed command changed the reading or lost the error. Error %q.", issue)
	}
	a.finishRun("/x", []byte("new\n"), nil)
	a.apply()
	state = a.s.State()
	if state["x"] != "new" || state["x_error"] != "" {
		t.Fatalf("The new answer did not clear the error. Got %v.", state)
	}
}
