package session

import "testing"

// A wake queued and not yet sent is lost with the queue, so the snapshot must
// carry its senders and give back the mail it had claimed. A wake being typed,
// and mail a hook announced since, must stay announced, or the agent is told
// twice. The live mark never moves, since a refused upgrade leaves the daemon
// running.
func TestHandoffGivesBackOnlyAnUntypedWake(t *testing.T) {
	origin := queueOrigin{kind: "pane", window: "sender", session: "s", outside: true}
	for _, tc := range []struct {
		name    string
		state   string
		claimed uint64
		mark    uint64
		want    uint64
		senders int
	}{
		{"before queuePrompt", "", 0, 3, 3, 1},
		{"waiting", queueWaiting, 0, 3, 3, 1},
		{"typed and not sent", queueStalled, 7, 3, 3, 1},
		{"being typed", queueDelivering, 7, 3, 7, 0},
		{"hook announced later mail", queueWaiting, 0, 9, 9, 1},
		{"hook announced later mail over a stalled wake", queueStalled, 7, 9, 9, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Daemon{}
			e := &queueEntry{state: tc.state}
			if tc.claimed != 0 {
				e.claim = &noticeClaim{id: tc.claimed}
			}
			if tc.state != "" {
				e.id = "q1"
				d.queue.panes = map[string]*paneQueue{"w": {entries: []*queueEntry{e}}}
			}
			d.mailWake.panes = map[string]*mailWakePane{"w": {
				sid: "s", entry: e,
				covered: []mailWakeSender{{id: 7, origin: origin, finished: delegateDone}},
			}}
			mail := handoffMail{Noticed: map[string]handoffNotice{"w": {ID: tc.mark}}}
			wakes := d.handoffMailWakes(&mail)
			if got := mail.Noticed["w"].ID; got != tc.want {
				t.Errorf("notice mark %d, want %d", got, tc.want)
			}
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
