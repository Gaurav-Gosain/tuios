package phone

import (
	"slices"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestConversationChangesWithoutGrowth(t *testing.T) {
	r := openTalk(t, 1, 320, 568, func(b *talkBack) { b.m.State.Agents[0].AgentSessionID = "first" })
	r.b.set(func(m *Machine) {
		m.State.Agents = slices.Clone(m.State.Agents)
		m.State.Agents[0].AgentSessionID = "second"
		r.b.entries[0].Text = "A different conversation"
	})
	r.a.Redraw()
	for range 10 {
		r.settle()
	}
	if r.talk().seen.AgentSessionID == "first" && !r.talk().busy {
		t.Fatal("The phone still shows the previous conversation after the agent ID changed.")
	}
	r.until("new conversation", func() bool { return r.HasText("A different conversation") })
	if r.HasText(lineOf(1)) || r.talk().seen != (dc.Expect{Harness: readerAt.Harness, AgentSessionID: "second"}) {
		t.Fatal("The conversation still refers to the previous agent.")
	}
}
