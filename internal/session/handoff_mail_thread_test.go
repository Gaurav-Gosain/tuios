package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"testing"
)

func TestHandoffKeepsThreadOfEvictedReply(t *testing.T) {
	b := newAgentBus()
	mb := newMailbox("sid", "work")
	b.boxes["sid"] = mb
	mb.noteEvictedThreads([]*AgentMessage{{ID: 7, ThreadID: 2}})
	data, err := jsonx.Marshal(b.handoffState())
	if err != nil {
		t.Fatal(err)
	}
	var h handoffMail
	if err = jsonx.Unmarshal(data, &h); err != nil {
		t.Fatal(err)
	}
	next := newAgentBus()
	next.restore(h, nil)
	if id := next.resolveThread("sid", 7); id != 2 {
		t.Errorf("thread lookup returned %d", id)
	}
	if id, gone := next.box("sid").threadFor(9, 7); id != 2 || !gone {
		t.Errorf("reply went to thread %d, evicted %v", id, gone)
	}
}
