package session

import (
	"reflect"
	"testing"
)

func TestHeldInputKeepsFrameBoundaries(t *testing.T) {
	c := NewTUIClient()
	frames := [][]byte{make([]byte, maxPasteBytes), {'x'}}
	c.inputHolds = map[string]*inputHold{"pane": {queue: frames}}
	got := c.TakeHeldInput()["pane"]
	if !reflect.DeepEqual(got, frames) {
		t.Fatal("Reconnect must send the full paste and the next key in separate frames.")
	}
}
