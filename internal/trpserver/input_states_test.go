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

// TestOutputOfAPaneWithNoInputState: a client can name so many panes that a new
// one gets no input state. The output of that pane must still flow. It stopped
// the whole server.
func TestOutputOfAPaneWithNoInputState(t *testing.T) {
	cs := &clientSession{attaches: map[uint64]*attachment{}, inputs: map[inputKey]*session.InputState{}}
	a := &attachment{cs: cs, id: 1}
	cs.attaches[1] = a
	for i := range maxInputStates {
		cs.inputState(1, strconv.Itoa(i))
	}
	ack := a.outputAcks(&linkConn{outputAcks: true}, "new")
	if seq, ok := ack(); ok || seq != 0 {
		t.Fatalf("a pane with no input acknowledges input %d", seq)
	}
}
