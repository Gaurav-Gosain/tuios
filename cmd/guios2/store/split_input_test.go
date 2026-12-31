package store

import (
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"testing"
)

func TestSplitInputNeedsCreationIDAndLiveStream(t *testing.T) {
	st := New(nil)
	st.Apply(&proto.State{Sessions: []proto.Session{{ID: "s", Panes: []proto.Pane{{ID: "old"}, {ID: "other"}, {ID: "new"}}}}})
	p := &proto.CreateParams{Split: "old"}
	st.opening = &splitInput{session: "s", preview: p}
	if !st.BufferSplit("old", []byte("echo one")) {
		t.Fatal("input escaped")
	}
	ready := false
	sent := ""
	st.Deliver = func(id string, b []byte) bool {
		if ready {
			sent += id + string(b)
		}
		return ready
	}
	st.FlushSplit("other")
	st.opening.target = "new"
	st.FlushSplit("new")
	st.BufferSplit("old", []byte("\r"))
	ready = true
	st.FlushSplit("other")
	st.FlushSplit("new")
	st.FlushSplit("new")
	if sent != "newecho one\r" || st.BufferSplit("old", nil) {
		t.Fatal(sent)
	}
}
