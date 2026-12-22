package session

import "testing"

// A wake queued and not yet typed is lost with the queue, so the snapshot must
// carry its senders, or the new image never wakes the agent. A wake being typed
// must not be carried, or the agent is told twice.
func TestHandoffCarriesOnlyAnUntypedWake(t *testing.T) {
	origin := queueOrigin{kind: "pane", window: "sender", session: "s", outside: true}
	for _, tc := range []struct {
		name    string
		state   string
		senders int
	}{
		{"waiting", queueWaiting, 1},
		{"being typed", queueDelivering, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Daemon{}
			e := &queueEntry{state: tc.state}
			d.queue.panes = map[string]*paneQueue{"w": {entries: []*queueEntry{e}}}
			d.mailWake.panes = map[string]*mailWakePane{"w": {
				session: "s", entry: e,
				covered: []mailWakeSender{{id: 7, origin: origin, finished: delegateDone}},
			}}
			wakes := d.handoffMailWakes()
			n := 0
			for _, w := range wakes {
				n += len(w.Senders)
			}
			if n != tc.senders {
				t.Fatalf("%d senders carried, want %d", n, tc.senders)
			}
			if n == 0 {
				return
			}
			want := handoffWakeSender{ID: 7, Finished: delegateDone, Kind: "pane", Window: "sender", Session: "s", Outside: true}
			if got := wakes[0].Senders[0]; got != want {
				t.Errorf("carried %+v, want %+v", got, want)
			}
		})
	}
}
