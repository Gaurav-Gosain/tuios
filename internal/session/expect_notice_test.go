package session

import (
	"strings"
	"testing"
	"time"
)

func TestExpectQueueNotice(t *testing.T) {
	for _, event := range []string{"window closes", "agent leaves"} {
		t.Run(event, func(t *testing.T) {
			d, _, sess, c, a, b := queueFixture(t)
			putAgent(t, sess, b, "codex", "c1", AgentStateWorking)
			target, _ := findWindowState(sess.GetState(), b)
			entries := []*queueEntry{
				{by: queueByHuman, submitted: 123},
				{by: queueByHuman, submissionUnknown: true},
				{mailWake: true},
				{by: queueByHuman, origin: queueOrigin{kind: queueByHuman}},
				{by: a, origin: queueOrigin{kind: "pane", session: "work", window: a}},
				{by: queueByLinkPrefix + "tablet", from: "human", origin: queueOrigin{kind: "link", peer: "tablet"}},
			}
			for _, e := range entries {
				e.text, e.expect = "private draft", &paneExpect{Harness: "codex"}
				if _, err := d.queuePrompt(sess, &target, e); err != nil {
					t.Fatal(err)
				}
			}
			if event == "window closes" {
				result(t, callP(c, t, "close-window", map[string]any{"session": "work", "window": b}))
				if _, ok := findWindowState(sess.GetState(), b); ok {
					t.Fatal("the pane is still open")
				}
			} else {
				setAgentState(t, c, "work", b, "none", "", "")
			}
			var notices []string
			eventually(t, "the Inbox reports the lost messages", 2*time.Second, func() bool {
				items, _ := listAttention(t, c, "")
				notices = nil
				for _, item := range items {
					if item["kind"] == AttentionNotice && item["window"] == b {
						notices = append(notices, item["summary"].(string))
					}
				}
				return len(notices) > 0
			})
			for _, e := range entries {
				sent, ok := d.queue.sent.get(e.id)
				if got, want := ok && sent.Dropped != "", !e.mailWake && !e.mayHaveSubmitted(); got != want {
					t.Errorf("message %s: dropped = %t, want %t", e.id, got, want)
				}
			}
			if event == "window closes" {
				if len(notices) != 1 || notices[0] != "3 queued messages did not reach the agent because the pane closed." {
					t.Fatalf("unexpected notices: %q", notices)
				}
				return
			}
			all := strings.Join(notices, "\n")
			if len(notices) != 3 || strings.Count(all, "Your message") != 1 || !strings.Contains(all, shortWindowID(a)) || !strings.Contains(all, "tablet") || strings.Contains(all, "private draft") {
				t.Errorf("wrong senders or message text in %q", all)
			}
		})
	}
}
