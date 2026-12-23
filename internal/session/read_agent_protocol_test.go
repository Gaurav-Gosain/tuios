package session

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func TestReadAgentLateEndWithoutPrompt(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	d.markProtocolPane(w, "acp")
	read := func(key string) map[string]any {
		return callP(dialVerb(t, sp), t, "read-agent", map[string]any{"session": "s", "window": w, "turn": key})
	}
	b := agentproto.TurnRecord{Conversation: "garden", Key: "b", Question: "What blooms?"}
	d.noteProtocolTurn(w, &b)
	d.noteProtocolTurn(w, &agentproto.TurnRecord{Conversation: "kitchen", Key: "a", Question: "What bakes?", Stop: agentproto.StopFinished, Answer: "Bread."})
	if got := read(""); len(readTurns(t, got)) != 0 || result(t, got)["open_turn"] == nil {
		t.Errorf("while B is open: %v", got)
	}
	b.Stop, b.Answer = agentproto.StopFinished, "Roses."
	d.noteProtocolTurn(w, &b)
	for key, want := range map[string]string{"": "Roses.", "b": "Roses.", "a": "Bread."} {
		if got := readTurns(t, read(key)); len(got) != 1 || got[0]["answer"] != want {
			t.Errorf("key %q gives %v, want %q", key, got, want)
		}
	}
}
