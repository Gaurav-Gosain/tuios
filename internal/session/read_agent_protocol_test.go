package session

import (
	"strconv"
	"strings"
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

func TestReadAgentProtocolHistoryLimit(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0]
	d.markProtocolPane(w.ID, "acp")
	for _, prompt := range []bool{false, true} {
		d.protoTurns.forget(w.ID)
		for i := range 6 {
			turn := ReadAgentTurn{Key: strconv.Itoa(i), Conversation: "garden"}
			if prompt {
				d.protoTurns.add(w.ID, turn)
			}
			turn.End, turn.Answer = "answered", strings.Repeat("x", 256<<10)
			d.protoTurns.add(w.ID, turn)
		}
		turns, _, err := d.conversationTurns(sess, w, "", nil)
		if err != nil || len(turns) != 4 || turns[0].Key != "2" || turns[3].Key != "5" {
			t.Errorf("prompt %t: kept %d turns, want the newest four, error %v", prompt, len(turns), err)
		}
	}
}
