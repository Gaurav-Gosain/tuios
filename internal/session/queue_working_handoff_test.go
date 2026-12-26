package session

import (
	"strings"
	"testing"
	"time"
)

func workingAfterStall(t *testing.T, d *Daemon, window string, pty *PTY) {
	t.Helper()
	q := &d.queue
	q.rest = time.Hour
	e := q.panes[window].entries[0]
	e.box = pty
	pty.noteOwnText(0)
	d.noteQueueEvent("work", SessionEvent{Type: EventAgentState, Window: window, State: AgentStateWorking.Name()})
	q.mu.Lock()
	defer q.mu.Unlock()
	if timer := q.panes[window].timer; timer != nil {
		timer.Stop()
	}
	if e.state != queueWaiting {
		t.Fatalf("working left the entry %q", e.state)
	}
}

func checkStallClose(t *testing.T, wire handoffQueue) {
	t.Helper()
	for _, event := range []SessionEvent{{Type: EventWindowClosed, Window: "w"}, {Type: EventAgentState, Window: "w", State: AgentStateNone.Name()}} {
		d := &Daemon{manager: new(Manager), attention: newAttentionStore(func(streamEvent) {}, nil)}
		d.queue.restore(wire)
		d.attention.openQueueStalled("work", &WindowState{ID: "w"})
		d.noteQueueEvent("work", event)
		d.attention.noteSessionEvent("work", event)
		items, _, _ := d.attention.list(attentionQuery{})
		if len(items) != 1 || items[0].Queued != "q2" || !strings.HasPrefix(items[0].Summary, "Your message") {
			t.Errorf("%s left %d notices, want only the failure for q2", event.Type, len(items))
		}
	}
}

func TestExpectWorkingBetweenHandoffs(t *testing.T) {
	for _, by := range []string{queueByHuman, "12345678"} {
		t.Run(by, func(t *testing.T) {
			wire := stalledQueueRecord(t, "legacy", true)
			r := &wire.Panes[0].Entries[0]
			r.By, r.Origin.Kind = by, queueByHuman
			if by != queueByHuman {
				r.Sender = "reviewer"
				r.Origin = handoffQueueOrigin{Kind: "pane", Window: by, Session: "work"}
			}
			var first Daemon
			first.queue.restore(wire)
			workingAfterStall(t, &first, "w", new(PTY))
			first.queue.sent.list = nil
			var next handoffQueue
			roundTripJSON(t, first.queue.handoffState(), &next)
			checkStallClose(t, next)
		})
	}
}

func TestExpectWorkingBeforeHandoff(t *testing.T) {
	for _, history := range []string{"stalled", "evicted", "waiting"} {
		t.Run(history, func(t *testing.T) {
			wire := stalledQueueRecord(t, "legacy", true)
			wire.Panes[0].Entries[0].Stalled = false
			switch history {
			case "evicted":
				wire.Sent = nil
			case "waiting":
				wire.Sent[0].Stalled = false
				wire.Sent[0].At = 0
			}
			var q agentQueues
			q.restore(wire)
			if history == "waiting" {
				_, _, notices := q.dropWindow("w")
				if len(notices) != 2 {
					t.Fatalf("lost an unsent prompt: %d notices", len(notices))
				}
				return
			}
			checkStallClose(t, wire)
			checkStallClose(t, q.handoffState())
		})
	}
}

func TestExpectNoSecondPaste(t *testing.T) {
	for _, way := range []string{"direct", "handoff", "legacy"} {
		t.Run(way, func(t *testing.T) {
			p, _ := expectPane(t)
			d, sess, b := p.d, p.sess, p.window
			putAgent(t, sess, b, "claude-code", "c1", AgentStateWorking)
			wire := stalledQueueRecord(t, "after Enter", true)
			rec := &wire.Panes[0]
			rec.Window, rec.SID = b, sess.ID
			rec.Entries = rec.Entries[:1]
			rec.Entries[0].Text = []byte("first")
			wire.Sent[0].Window, wire.Sent[0].Session = b, sess.ID
			wire.Typed[0].Window = b
			want := bracketedPasteStart + "first" + bracketedPasteEnd + "\r"
			if _, err := p.pty.Write([]byte(want)); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the first submission", time.Second, func() bool { return p.received() == want })
			paintPane(t, p.pty, proofBox+"\r\n❯ first\r\n"+proofBox)
			owner := d
			if way != "direct" {
				owner = new(Daemon)
			}
			owner.queue.restore(wire)
			workingAfterStall(t, owner, b, p.pty)
			paintPane(t, p.pty, proofBox+"\r\n❯\r\n"+proofBox)
			if owner != d {
				var next handoffQueue
				roundTripJSON(t, owner.queue.handoffState(), &next)
				if way == "legacy" {
					next.Panes[0].Entries[0].Submitted = nil
					next.Panes[0].Entries[0].Asks = ""
				}
				d.queue.restore(next)
				d.resumeQueues()
			}
			d.queue.mu.Lock()
			d.queue.rest = 20 * time.Millisecond
			d.queue.mu.Unlock()
			putAgent(t, sess, b, "claude-code", "c1", AgentStateDone)
			time.Sleep(60 * time.Millisecond)
			d.deliverQueued(b)
			eventually(t, "delivery settles", 2*time.Second, func() bool {
				d.queue.mu.Lock()
				defer d.queue.mu.Unlock()
				pq := d.queue.panes[b]
				return pq == nil || !pq.delivering
			})
			expectInput(t, p, want)
		})
	}
}

func TestExpectStallNotice(t *testing.T) {
	w := WindowState{ID: "w", CustomName: "worker"}
	got := queueStalledSummary(&w)
	if strings.Contains(got, "Your") || !strings.Contains(got, "cannot confirm") || !strings.Contains(got, "worker") {
		t.Errorf("stall notice: %q", got)
	}
	if got := queueHeldSummary(mailHeldBox); strings.Contains(got, "Your queued message") {
		t.Errorf("held notice: %q", got)
	}
}
