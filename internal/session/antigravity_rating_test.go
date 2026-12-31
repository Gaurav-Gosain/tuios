package session

import (
	"strings"
	"testing"
	"time"
)

func TestAntigravitySkipsOnlyRating(t *testing.T) {
	const rating = "How would you rate this response?\r\n  1 Bad   2 Okay   3 Good   0 Skip\r\n"
	const box = proofBox + "\r\n>\r\n" + proofBox + "\r\n? for shortcuts"
	for _, mail := range []bool{false, true} {
		p := recordedAgent(t, "agy")
		reportAs(t, p.sess, p.window, AgentStateIdle, "antigravity")
		paintPane(t, p.pty, strings.Replace(rating, "How would you rate this response?", "Allow this command?", 1)+box)
		if mail {
			p.mail("continue")
		} else {
			w, _, _ := currentAgentTurn(p.sess, p.window)
			if _, err := p.d.queuePrompt(p.sess, &w, &queueEntry{origin: queueOrigin{kind: queueByShell}, text: "continue"}); err != nil {
				t.Fatal(err)
			}
		}
		eventually(t, "wait for the unknown menu", 2*time.Second, func() bool {
			q := &p.d.queue
			q.mu.Lock()
			defer q.mu.Unlock()
			pq := q.panes[p.window]
			return pq != nil && len(pq.entries) > 0 && pq.entries[0].waits == mailHeldScreen
		})
		if got := p.received(); got != "" {
			t.Fatalf("typed into the unknown menu: %q", got)
		}
		paintPane(t, p.pty, rating+strings.Replace(box, ">", "> my draft", 1))
		time.Sleep(120 * time.Millisecond)
		if got := p.received(); got != "" {
			t.Fatalf("typed over a draft: %q", got)
		}
		paintPane(t, p.pty, rating+box)
		eventually(t, "only Skip reaches the rating", 2*time.Second, func() bool { return p.received() == "0" })
		time.Sleep(120 * time.Millisecond)
		if got := p.received(); got != "0" {
			t.Fatalf("typed before dismissal: %q", got)
		}
		paintPane(t, p.pty, box)
		eventually(t, "one paste after dismissal", 2*time.Second, func() bool {
			return strings.HasPrefix(p.received(), "0"+bracketedPasteStart) && strings.HasSuffix(p.received(), bracketedPasteEnd+"\r")
		})
		reportAs(t, p.sess, p.window, AgentStateWorking, "antigravity")
	}
}
