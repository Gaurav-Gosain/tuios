package session

import (
	"encoding/json"
	"testing"
)

func TestQueueBoundaryExactAnswer(t *testing.T) {
	var pos promptPosition
	if err := json.Unmarshal([]byte(`{"protocol":true,"ticket":"qs.correct","pid":42,"thread":"thread"}`), &pos); err != nil {
		t.Fatal(err)
	}
	sent := []sentPrompt{{ID: "q1", First: "same", Position: pos}}
	for _, tc := range []struct {
		key, thread string
		pid, want   int
	}{
		{"human", "thread", 42, -1}, {"qs.correct", "thread", 43, -1}, {"qs.correct", "other", 42, -1}, {"qs.correct", "thread", 42, 0},
	} {
		turn := ReadAgentTurn{Key: tc.key, Question: "same", Conversation: tc.thread, reporterPID: tc.pid}
		turn.joinSelf()
		if got := answeringTurn(sent, "q1", []ReadAgentTurn{turn}, true); got != tc.want {
			t.Errorf("%+v matched %d", tc, got)
		}
	}
}
