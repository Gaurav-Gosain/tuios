package session

import (
	"strings"
	"testing"
	"time"
)

func TestCodexRetriesOnlyItsOwnPrompt(t *testing.T) {
	for _, tc := range []struct {
		name, text, shown string
		human             bool
		enters            int
	}{
		{"missed twice", "next", "next", false, 3},
		{"two lines", "next\nstep", "next\r\n  step", false, 3},
		{"changed", "next\nstep", "next\r\n  stop", false, 1},
		{"human", "next\nstep", "next\r\n  step", true, 1},
		{"extra", "next", "next\r\n  step", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
			p.d.promptStallOverride = 200 * time.Millisecond
			finished := make(chan string, 1)
			go func() {
				status, _, _ := p.d.typeFirstPrompt(p.sess, p.window, "codex", tc.text)
				finished <- status
			}()
			eventually(t, "first Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
			if tc.human {
				p.pty.noteHumanKey([]byte("x"))
			}
			paintPane(t, p.pty, "› "+tc.shown+"\r\n\r\n  ? for shortcuts")
			if status := <-finished; status != PromptStalled {
				t.Errorf("got %s", status)
			}
			want := bracketedPasteStart + tc.text + bracketedPasteEnd + strings.Repeat("\r", tc.enters)
			if got := p.received(); got != want {
				t.Errorf("input %q, want %q", got, want)
			}
		})
	}
}

// TestQueueRetriesALaunchPrompt leaves the first prompt of Codex in its box and
// queues another. The queue presses Enter three times for the first one, and
// stops when somebody else types.
func TestQueueRetriesALaunchPrompt(t *testing.T) {
	for _, typed := range []string{"", "z"} {
		t.Run("typed "+typed, func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
			p.d.promptStallOverride = 200 * time.Millisecond
			finished := make(chan string, 1)
			go func() {
				status, _, _ := p.d.typeFirstPrompt(p.sess, p.window, "codex", "next")
				finished <- status
			}()
			launch := bracketedPasteStart + "next" + bracketedPasteEnd
			eventually(t, "first Enter", 2*time.Second, func() bool { return p.received() == launch+"\r" })
			paintPane(t, p.pty, "› next\r\n\r\n  ? for shortcuts")
			if status := <-finished; status != PromptStalled || p.received() != launch+"\r\r\r" {
				t.Fatalf("the launch ended with %s and input %q", status, p.received())
			}
			target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
			if _, err := p.d.queuePrompt(p.sess, target, &queueEntry{origin: queueOrigin{kind: queueByShell}, text: "later"}); err != nil {
				t.Fatal(err)
			}
			want := launch + strings.Repeat("\r", 4)
			eventually(t, "the first Enter of the queue", 3*time.Second, func() bool { return p.received() == want })
			if typed == "" {
				want += "\r\r"
				eventually(t, "two more", 3*time.Second, func() bool { return p.received() == want })
			} else {
				if _, err := p.pty.Write([]byte(typed)); err != nil {
					t.Fatal(err)
				}
				want += typed
			}
			eventually(t, "the queue waits for the box", 3*time.Second, func() bool {
				return expectQueueState(p, queueWaiting) && p.d.queue.draftHeld(p.window)
			})
			if got := p.received(); got != want {
				t.Errorf("input %q, want %q", got, want)
			}
		})
	}
}

func TestQueueTellsSenderWhenCodexStalls(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 200 * time.Millisecond
	target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	e := &queueEntry{origin: queueOrigin{kind: "pane", window: p.lead, session: p.sess.Name()}, text: "next"}
	result, err := p.d.queuePrompt(p.sess, target, e)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "first Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
	paintPane(t, p.pty, "› next\r\n  ? for shortcuts")
	eventually(t, "the queue stalls", 3*time.Second, func() bool { return expectQueueState(p, queueStalled) })
	eventually(t, "the sender gets the stalled message ID and target", time.Second, p.toldLead(result.ID))
	if got := p.received(); got != bracketedPasteStart+"next"+bracketedPasteEnd+"\r\r\r" {
		t.Errorf("input %q", got)
	}
}
