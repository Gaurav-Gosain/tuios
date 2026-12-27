package session

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func expectManifest(t *testing.T, q *agentQueues) []byte {
	t.Helper()
	var buf bytes.Buffer
	mw, err := newManifestWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := mw.json(handoffRecHeader, handoffHeader{Version: HandoffVersion}); err != nil {
		t.Fatal(err)
	}
	if err := mw.json(handoffRecDaemon, handoffDaemon{Queue: q.handoffState()}); err != nil {
		t.Fatal(err)
	}
	if _, err := mw.finish(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func waitingForAgent(window, sid string) *agentQueues {
	e := &queueEntry{id: "q1", text: "for first", by: queueByShell, origin: queueOrigin{kind: queueByShell}, state: queueWaiting, conv: "c1", expect: &paneExpect{Harness: "claude-code", AgentSessionID: "c1"}}
	return &agentQueues{panes: map[string]*paneQueue{window: {sid: sid, session: "work", entries: []*queueEntry{e}}}}
}

func TestExpectQueueHandoff(t *testing.T) {
	for _, change := range []string{"same conversation", "new conversation", "older reader"} {
		t.Run(change, func(t *testing.T) {
			p, _ := expectPane(t)
			b, sess, d := p.window, p.sess, p.d
			putAgent(t, sess, b, "claude-code", "c1", AgentStateWorking)
			wire := expectManifest(t, waitingForAgent(b, sess.ID))
			m, err := readHandoffManifest(bytes.NewReader(wire))
			if err != nil {
				t.Fatal(err)
			}
			if change == "older reader" {
				m.Daemon.Queue.Panes[0].Entries[0].Expect = nil
			}
			d.queue.restore(m.Daemon.Queue)
			conv := "c2"
			if change == "same conversation" {
				conv = "c1"
			}
			putAgent(t, sess, b, "claude-code", conv, AgentStateDone)
			time.Sleep(2 * d.queue.restFor())
			d.deliverQueued(b)
			want := ""
			if change == "same conversation" {
				want = bracketedPasteStart + "for first" + bracketedPasteEnd + "\r"
				eventually(t, "the queued prompt and Enter arrive", time.Second, func() bool { return p.received() == want })
			} else if !expectQueueState(p, queueAsks) {
				t.Error("the daemon did not hold the entry for the person")
			}
			expectInput(t, p, want)
		})
	}
}

func TestExpectSubmittedOnHandoff(t *testing.T) {
	for _, change := range []string{"direct", "handoff"} {
		t.Run(change, func(t *testing.T) {
			q := waitingForAgent("w", "sid")
			sent := q.panes["w"].entries[0]
			sent.state, sent.submitted = queueStalled, 123
			q.panes["w"].entries = append(q.panes["w"].entries, &queueEntry{id: "q2", state: queueWaiting, by: queueByHuman})
			if change == "handoff" {
				m, err := readHandoffManifest(bytes.NewReader(expectManifest(t, q)))
				if err != nil {
					t.Fatal(err)
				}
				q = &agentQueues{}
				q.restore(m.Daemon.Queue)
				if at := q.panes["w"].entries[0].submitted; at != 123 {
					t.Errorf("handoff restored submission time %d", at)
				}
			}
			_, _, notices := q.dropWindow("w")
			if len(notices) != 1 || notices[0].Queued != "q2" || !strings.HasPrefix(notices[0].Summary, "Your message") {
				for _, it := range notices {
					t.Log(it.Queued, it.Summary)
				}
				t.Fatal("only the waiting prompt should get a failure notice")
			}
		})
	}
}
