package trpserver

import (
	"strconv"
	"testing"

	"tuios.dev/trp/session"
)

// TestInputStatesOfOneSessionAreBounded: a client names the pane of an input
// stream, and each new name added a state that lived as long as the session.
func TestInputStatesOfOneSessionAreBounded(t *testing.T) {
	cs := &clientSession{attaches: map[uint64]*attachment{1: {}, 2: {}}, inputs: map[inputKey]*session.InputState{}}
	refused := 0
	for i := range maxInputStates + 200 {
		if cs.inputState(1, strconv.Itoa(i)) == nil {
			refused++
		}
	}
	if len(cs.inputs) > maxInputStates || refused != 200 {
		t.Fatalf("the session holds %d states and refused %d, want at most %d and 200", len(cs.inputs), refused, maxInputStates)
	}
	delete(cs.attaches, 1)
	if cs.inputState(2, "pane") == nil {
		t.Fatal("ASSERTION: the states of an ended attach keep a new one from typing")
	}
}
