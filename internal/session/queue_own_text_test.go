package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOwnTextBeforeQueue(t *testing.T) {
	for _, change := range []string{"unchanged", "already different", "different", "indentation", "extra line", "key", "owner", "question", "replaced", "handoff", "mail"} {
		t.Run(change, func(t *testing.T) {
			p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+proofClaudeBox+"cat > \"$out\"\n")
			d, q, pty := p.d, &p.d.queue, p.pty
			d.promptStallOverride = 80 * time.Millisecond
			raw := jsonParams(map[string]any{"session": "proof", "window": p.window, "text": "earlier"})
			if _, err := d.verbSendText(&connState{paneOnly: true}, []byte(raw)); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the earlier write arrives", time.Second, func() bool { return p.received() == "earlier" })
			show := func(text string) { paintPane(t, pty, proofBox+"\r\n❯ "+text+"\r\n"+proofBox) }
			show("earlier")
			if change == "already different" {
				show("other")
			}
			pty.inputMu.Lock()
			release := sync.OnceFunc(pty.inputMu.Unlock)
			defer release()
			target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
			add := func() *queueEntry {
				e := &queueEntry{origin: queueOrigin{kind: queueByShell}, text: "next", mailWake: change == "mail"}
				if _, err := d.queuePrompt(p.sess, target, e); err != nil {
					t.Fatal(err)
				}
				return e
			}
			e := add()
			if change != "mail" && change != "already different" {
				eventually(t, "Enter waits for the input lock", 2*time.Second, pty.deliveryHold.on.Load)
			}
			want := "earlier"
			switch change {
			case "unchanged":
				want += "\r\r\r"
			case "different":
				show("another draft")
			case "indentation":
				show(" earlier")
			case "extra line":
				show("earlier\r\n  more")
			case "key":
				pty.noteHumanKey([]byte("x"))
			case "owner":
				pty.noteOwnText(pty.humanKeyAt.Load())
			case "question":
				paintPane(t, pty, "Select model\r\n ❯ 1. Opus\r\n   2. Sonnet\r\n Enter to confirm · Esc to exit")
			case "replaced":
				next := add()
				q.mu.Lock()
				q.removeLocked(p.window, q.panes[p.window], func(x *queueEntry) bool { return x == e })
				q.mu.Unlock()
				e = next
			case "handoff":
				q.mu.Lock()
				q.closed = true
				q.mu.Unlock()
			}
			release()
			eventually(t, "the waiting entry stays behind the draft", 3*time.Second, func() bool {
				q.mu.Lock()
				defer q.mu.Unlock()
				pq := q.panes[p.window]
				return q.typing == 0 && pq != nil && !pq.delivering && len(pq.entries) == 1 && pq.entries[0] == e &&
					e.state == queueWaiting && e.submitted == 0 && (pq.draftSince != 0 || change == "question" || change == "handoff")
			})
			if _, err := pty.Write([]byte("!")); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the pane drains", time.Second, func() bool { return strings.HasSuffix(p.received(), "!") })
			if got := p.received(); got != want+"!" {
				t.Fatalf("got %q, want %q", got, want+"!")
			}
		})
	}
}

func TestQueueChecksTheDraftBeforeFirstEnter(t *testing.T) {
	row, suffix := strings.Repeat("abc", 24), strings.Repeat(" abc", 18)
	for _, tc := range []struct {
		name, prompt, shown string
		submit              bool
	}{
		{"draft", "next", "changed", false},
		{"owner", "next", "next", false},
		{"key", "next", "next", false},
		{"extra line", "next", "next\r\n  changed", false},
		{"different lines", "next", "changed\r\n  more", false},
		{"changed second line", "next\nsecond", "next\r\n  changed", false},
		{"matching lines", "next\nsecond", "next\r\n  second", true},
		{"short split", "next", "ne\r\n  xt", true},
		{"short split with suffix", "next" + suffix, "ne\r\n  xt" + suffix, true},
		{"early word break", "go now" + suffix, "go\r\n  now" + suffix, true},
		{"word wrap", row + " next item", row + "\r\n  next item", true},
		{"long wrap", row + row, row + "\r\n  " + row, true},
		{"blank paragraph", "next\n\nsecond", "next\r\n\r\n  second", true},
		{"missing blank", "next\n\nsecond", "next\r\n  second", true},
		{"extra blank", "next\nsecond", "next\r\n\r\n  second", true},
		{"short prefix", strings.Repeat("next", 50), "ne", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+proofClaudeBox+"cat > \"$out\"\n")
			p.d.promptStallOverride = 100 * time.Millisecond
			done := make(chan string, 1)
			go func() {
				status, _, _, _ := p.d.typePromptWhile(p.sess, p.window, []string{tc.prompt}, nil, inputQueued)
				done <- status
			}()
			want := bracketedPasteStart + tc.prompt + bracketedPasteEnd
			eventually(t, "the paste arrives", time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			switch tc.name {
			case "owner":
				p.pty.noteOwnText(p.pty.humanKeyAt.Load())
			case "key":
				p.pty.noteHumanKey([]byte("x"))
			}
			if tc.submit {
				want += "\r"
			}
			paintPane(t, p.pty, proofBox+"\r\n❯ "+tc.shown+"\r\n"+proofBox)
			status := <-done
			if _, err := p.pty.Write([]byte("!")); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the pane drains", time.Second, func() bool { return strings.HasSuffix(p.received(), "!") })
			if got := p.received(); status != PromptStalled || got != want+"!" {
				t.Fatalf("status %s, input %q, want %q", status, got, want+"!")
			}
		})
	}
}

func TestOwnTextTakenBeforeQueuedPrompt(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+proofClaudeBox+"cat > \"$out\"\n")
	eventually(t, "the initial prompt box is empty", 5*time.Second, func() bool {
		box := p.d.readMailBox(p.sess, p.window, p.pty, "claude-code")
		return box.Known && !box.Draft && !box.Cut && !box.Form
	})
	raw := jsonParams(map[string]any{"session": "proof", "window": p.window, "text": "earlier"})
	if _, err := p.d.verbSendText(&connState{paneOnly: true}, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the earlier write arrives", time.Second, func() bool { return p.received() == "earlier" })
	paintPane(t, p.pty, proofBox+"\r\n❯ earlier\r\n"+proofBox)
	target, _ := findWindowStatePtr(p.sess.GetState(), p.window)
	e := &queueEntry{origin: queueOrigin{kind: queueByShell}, text: "next"}
	if _, err := p.d.queuePrompt(p.sess, target, e); err != nil {
		t.Fatal(err)
	}
	take := func(want string) {
		t.Helper()
		eventually(t, "the prompt arrives once", 3*time.Second, func() bool { return p.received() == want })
		paintPane(t, p.pty, proofBox+"\r\n❯\r\n"+proofBox)
		for _, state := range []AgentState{AgentStateWorking, AgentStateDone} {
			if _, _, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: state, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	take("earlier\r")
	want := "earlier\r" + bracketedPasteStart + "next" + bracketedPasteEnd + "\r"
	take(want)
	eventually(t, "the queue is empty", 2*time.Second, func() bool { return p.d.queue.count(p.window) == 0 })
	if got := p.received(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
