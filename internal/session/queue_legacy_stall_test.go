package session

import (
	"encoding/json"
	"slices"
	"testing"
)

func stalledQueueRecord(t *testing.T, state string, withTime bool) handoffQueue {
	t.Helper()
	var wire handoffQueue
	if err := json.Unmarshal([]byte(`{
		"panes":[{"window":"w","session":"work","sid":"sid","entries":[
			{"id":"q1","by":"shell","origin":{"kind":"shell"},"at":100,"stalled":true},
			{"id":"q2","by":"human","origin":{"kind":"human"},"at":101}
		]}],
		"typed":[{"window":"w","session":"work","at":123}],
		"sent":[{"id":"q1","window":"w","session":"sid","at":120,"stalled":true}]
	}`), &wire); err != nil {
		t.Fatal(err)
	}
	if !withTime {
		wire.Typed = nil
	}
	if state == "legacy" {
		return wire
	}
	var source agentQueues
	source.restore(wire)
	e := &queueEntry{id: "q1", by: queueByShell, origin: queueOrigin{kind: queueByShell}, state: queueStalled}
	if state == "after Enter" {
		e.submitted = 121
	}
	source.panes["w"].entries[0] = e
	return source.handoffState()
}

func TestExpectLegacyStallOnClose(t *testing.T) {
	for _, state := range []string{"legacy", "before Enter", "after Enter"} {
		t.Run(state, func(t *testing.T) {
			want := []string{"q2"}
			if state == "before Enter" {
				want = []string{"q1", "q2"}
			}
			for _, withTime := range []bool{true, false} {
				wire := stalledQueueRecord(t, state, withTime)
				for hops := 1; hops <= 2; hops++ {
					var decoded handoffQueue
					roundTripJSON(t, wire, &decoded)
					var q agentQueues
					q.restore(decoded)
					wire = q.handoffState()
					_, _, notices := q.dropWindow("w")
					var got []string
					for _, it := range notices {
						got = append(got, it.Queued)
					}
					if !slices.Equal(got, want) {
						t.Errorf("after %d handoffs with pane time %v, failures for %v, want %v", hops, withTime, got, want)
					}
				}
			}
		})
	}
}
