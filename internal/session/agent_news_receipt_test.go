package session

import (
	"strings"
	"testing"
	"time"
)

func TestNewsReceiptAcrossQuestion(t *testing.T) {
	for _, state := range []AgentState{AgentStateDone, AgentStateIdle, AgentStateErrored, AgentStateWorking, AgentStateUnknown} {
		t.Run(state.Name(), func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			s, lead, id := twoWindowSession(t, d, "crew")
			l := newsLead{ref: PaneRef{Session: s.Name(), Window: lead}}
			s.setAgentParent(id, &agentParent{ref: l.ref, link: AgentLink{Root: l.ref, Depth: 1}})
			c := &connState{}
			c.paneBound.Store(&id)
			newsState(t, s, id, AgentStateWorking, "")
			if _, err := d.sendAgentMessage(c, sendAgentMessageParams{Session: s.Name(), From: id, To: lead, Text: "first report"}, true); err != nil {
				t.Fatal(err)
			}
			if state == AgentStateUnknown {
				if s.markSilent(time.Now().Add(time.Hour), time.Minute) != 1 {
					t.Fatal("The worker did not become silent.")
				}
			} else if state != AgentStateWorking {
				newsState(t, s, id, state, "first report")
			}
			before, _ := findWindowState(s.GetState(), id)
			newsState(t, s, id, AgentStateNeedsInput, "What next?")
			newsState(t, s, id, AgentStateWorking, "")
			newsState(t, s, id, AgentStateDone, "unmailed result")
			if w, _ := findWindowState(s.GetState(), id); w.CompletionSeq != before.CompletionSeq+1 {
				t.Fatalf("Unexpected completion count %d", w.CompletionSeq)
			}
			line, _, _, ok := d.newsLineOf(l, childNews{window: id, finished: true})
			if state == AgentStateWorking || state == AgentStateUnknown {
				if ok {
					t.Fatal("A question inside the turn erased a current report.")
				}
			} else if !ok || !strings.Contains(line.text, "unmailed result") {
				t.Fatal("An earlier report hid the new answer.")
			}
		})
	}
}
