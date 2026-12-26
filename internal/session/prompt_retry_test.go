package session

import (
	"strings"
	"testing"
	"time"
)

func TestRetryRequiresTheSameIdleDraft(t *testing.T) {
	for _, tc := range []struct {
		name, screen string
		enters       int
	}{
		{"working", "• Working (2s • esc to interrupt)\r\n› next\r\n  ? for shortcuts", 1},
		{"idle", "› next\r\n  ? for shortcuts", 2},
		{"changed", "› another draft\r\n  ? for shortcuts", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
			p.d.promptStallOverride = 250 * time.Millisecond
			finished := make(chan string, 1)
			go func() {
				status, _, _, _ := p.d.typePromptWhile(p.sess, p.window, []string{"next"}, nil, inputMail)
				finished <- status
			}()
			eventually(t, "the first Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
			paintPane(t, p.pty, tc.screen)
			if status := <-finished; status != PromptStalled {
				t.Errorf("unconfirmed prompt: %s", status)
			}
			if tc.name == "idle" {
				p.d.typePromptWhile(p.sess, p.window, nil, nil, inputOwn)
			}
			if got := p.received(); got != bracketedPasteStart+"next"+bracketedPasteEnd+strings.Repeat("\r", tc.enters) {
				t.Fatalf("input %q, want %d Enter keys", got, tc.enters)
			}
		})
	}
}

func TestQueueNeverRetriesAStalledDraft(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.pty.noteOwnText(0)
	p.pty.ownTextAt.Store(time.Now().Add(-time.Minute).UnixNano())
	paintPane(t, p.pty, "› another draft\r\n  ? for shortcuts")
	target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	g := p.d.readDraftGate(p.sess, target)
	if !g.own {
		t.Fatal("the queue did not see the earlier paste")
	}
	pq := &paneQueue{entries: []*queueEntry{{box: p.pty, submitted: 1, mailWake: true}}}
	q := &p.d.queue
	q.mu.Lock()
	then := q.ownTextLocked(p.d, p.sess, target, pq, &g)
	q.mu.Unlock()
	if then != nil || pq.delivering || !g.draft {
		t.Fatal("the queue scheduled another Enter for an unverified draft")
	}
}
