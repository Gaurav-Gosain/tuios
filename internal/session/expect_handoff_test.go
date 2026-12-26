package session

import (
	"bytes"
	"strings"
	"testing"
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
