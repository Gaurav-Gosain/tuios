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
			for _, e := range []*queueEntry{
				{by: queueByHuman, origin: queueOrigin{kind: queueByHuman}},
				{by: a, origin: queueOrigin{kind: "pane", session: "work", window: a}},
				{by: queueByLinkPrefix + "tablet", from: "human", origin: queueOrigin{kind: "link", peer: "tablet"}},
			} {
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
			eventually(t, "each sender has a failure notice", 2*time.Second, func() bool {
				items, _ := listAttention(t, c, "")
				notices = nil
				for _, item := range items {
					if item["kind"] == AttentionNotice && item["window"] == b {
						notices = append(notices, item["summary"].(string))
					}
				}
				return len(notices) == 3
			})
			all := strings.Join(notices, "\n")
			if strings.Count(all, "Your message") != 1 || !strings.Contains(all, shortWindowID(a)) || !strings.Contains(all, "tablet") || strings.Contains(all, "private draft") {
				t.Errorf("wrong senders or message text in %q", all)
			}
			if event == "window closes" && strings.Count(all, "closed") != 3 {
				t.Errorf("missing reason in %q", all)
			}
		})
	}
}
