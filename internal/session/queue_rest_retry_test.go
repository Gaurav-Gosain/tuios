package session

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestQueuedEnterAtRest(t *testing.T) {
	for _, change := range []string{"unchanged", "different", "wrapped", "human", "owner", "question", "protocol", "another turn", "removed", "mail"} {
		t.Run(change, func(t *testing.T) {
			full := strings.Replace(proofClaudeBox, "❯", "❯ run the tests", 1)
			d, sess, c, window, pty, path := startQueueClaudeStandIn(t, "stty raw -echo\n"+proofClaudeBox+
				"IFS= read -r -d '~' start; IFS= read -r -d '~' line\nprintf '%s~%s~' \"$start\" \"$line\" > \"$out\"\n"+
				full+"cat >> \"$out\"; :\n")
			sent, drawn := make(chan struct{}), make(chan struct{})
			draw := sync.OnceFunc(func() { close(drawn) })
			defer draw()
			firstEnter := sync.OnceFunc(func() { close(sent) })
			d.queue.beforeWait = func(string) { firstEnter(); <-drawn }
			if change == "mail" {
				from := sess.GetState().Windows[0].ID
				p := &mailPane{d: d, sess: sess, lead: from, window: window, pty: pty}
				queueRetryMail(t, p, "run the tests")
			} else {
				result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": window, "text": "run the tests"}))
			}
			select {
			case <-sent:
			case <-time.After(5 * time.Second * testDeadlineScale):
				t.Fatal("the first Enter was not sent")
			}
			eventually(t, "the box shows the text", 5*time.Second, func() bool { return d.ownTextInBox(sess, window) })
			draw()
			stalled := func() bool {
				d.queue.mu.Lock()
				defer d.queue.mu.Unlock()
				pq := d.queue.panes[window]
				return pq != nil && len(pq.entries) == 1 && pq.entries[0].state == queueStalled
			}
			eventually(t, "the message stalls", 3*time.Second, stalled)
			read := func() string {
				data, _ := os.ReadFile(path)
				return string(data)
			}
			want := bracketedPasteStart + "run the tests" + bracketedPasteEnd + "\r\r"
			eventually(t, "the agent reads two Enters", 5*time.Second, func() bool { return read() == want })

			rest := func() {
				setAgentState(t, c, "work", window, "working", "", "")
				setAgentState(t, c, "work", window, "done", "", "")
			}
			pty.inputMu.Lock()
			release := sync.OnceFunc(pty.inputMu.Unlock)
			defer release()
			rest()
			if change == "mail" {
				eventually(t, "mail waits behind the draft", 2*time.Second, func() bool { return d.queue.draftHeld(window) })
			} else {
				eventually(t, "the retry waits for the input lock", 2*time.Second, pty.deliveryHold.on.Load)
			}
			switch change {
			case "unchanged":
				want += "\r"
			case "different":
				paintPane(t, pty, proofBox+"\r\n❯ another draft\r\n"+proofBox)
			case "wrapped":
				paintPane(t, pty, proofBox+"\r\n❯ run the tests\r\n  another line\r\n"+proofBox)
			case "human":
				pty.noteHumanKey([]byte("x"))
			case "owner":
				pty.noteOwnText(pty.humanKeyAt.Load())
			case "question":
				paintPane(t, pty, "Select model\r\n ❯ 1. Opus\r\n   2. Sonnet\r\n Enter to confirm · Esc to exit")
			case "protocol":
				d.markProtocolPane(window, "codex")
				defer d.unmarkProtocolPane(window)
			case "another turn":
				rest()
			case "removed":
				d.queue.dropWindow(window)
			}
			release()
			eventually(t, "the retry finishes", 2*time.Second, func() bool {
				d.queue.mu.Lock()
				defer d.queue.mu.Unlock()
				return !pty.deliveryHold.on.Load() && d.queue.typing == 0
			})
			if change == "unchanged" {
				if !stalled() {
					t.Error("the entry lost its stalled state after the last Enter")
				}
				rest()
				eventually(t, "a fourth Enter is held", 2*time.Second, func() bool { return d.queue.draftHeld(window) })
			}
			if _, err := pty.Write([]byte("!")); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the reader drained the pane", time.Second, func() bool { return strings.HasSuffix(read(), "!") })
			if got := read(); got != want+"!" {
				t.Fatalf("after rest: got %q, want %q", got, want+"!")
			}
		})
	}
}
