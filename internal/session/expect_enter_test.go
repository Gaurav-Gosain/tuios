package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func expectPane(t *testing.T) (*mailPane, *verbConn) {
	t.Helper()
	d, sess, c, b, pty, path := startQueueClaudeStandIn(t, "stty raw -echo\n"+proofClaudeBox+"cat > \"$out\"\n")
	return &mailPane{d: d, sess: sess, window: b, pty: pty, got: path}, c
}

func expectInput(t *testing.T, p *mailPane, want string) {
	t.Helper()
	if _, err := p.pty.Write([]byte("!")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the pane drains", time.Second, func() bool { return strings.HasSuffix(p.received(), "!") })
	if got := p.received(); got != want+"!" {
		t.Fatalf("got %q, want %q", got, want+"!")
	}
}

func expectQueueState(p *mailPane, state string) bool {
	q := &p.d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[p.window]
	if q.typing != 0 || p.pty.deliveryHold.on.Load() {
		return false
	}
	if state == "" {
		return pq == nil || len(pq.entries) == 0
	}
	return pq != nil && !pq.delivering && len(pq.entries) == 1 && pq.entries[0].state == state
}

func holdUntil(t *testing.T) (hook func(string), release func()) {
	t.Helper()
	done := make(chan struct{})
	release = sync.OnceFunc(func() { close(done) })
	t.Cleanup(release)
	return func(string) { <-done }, release
}

func TestExpectPriorEnter(t *testing.T) {
	for _, change := range []string{"cancel", "earlier conversation", "unknown earlier conversation", "unknown keys", "unknown buffer", "queued conversation"} {
		t.Run(change, func(t *testing.T) {
			p, c := expectPane(t)
			b, sess := p.window, p.sess
			id := "c1"
			if strings.HasPrefix(change, "unknown") {
				id = ""
			}
			putAgent(t, sess, b, "claude-code", id, AgentStateDone)
			x := map[string]any{"harness": "claude-code", "agent_session_id": "c1"}
			params := map[string]any{"session": "work", "window": b, "expect": x}
			send := p.d.verbSendText
			want := "earlier"
			switch change {
			case "unknown keys":
				params["keys"], params["literal"] = want, true
				send = p.d.verbSendKeys
			case "unknown buffer":
				result(t, callP(c, t, "set-buffer", map[string]any{"name": "one", "data": want}))
				params["name"] = "one"
				send = p.d.verbPasteBuffer
				want = bracketedPasteStart + want + bracketedPasteEnd
			default:
				params["text"] = want
			}
			if _, err := send(&connState{paneOnly: true}, mustJSON(params)); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the earlier write arrives", time.Second, func() bool { return p.received() == want })
			if draft := p.pty.priorDraft.Load(); draft == nil || draft.conv != "c1" {
				t.Fatal("the saved draft lost its original conversation")
			}
			paintPane(t, p.pty, proofBox+"\r\n❯ earlier\r\n"+proofBox)
			p.pty.inputMu.Lock()
			release := sync.OnceFunc(p.pty.inputMu.Unlock)
			defer release()
			state := queueWaiting
			if change == "earlier conversation" || id == "" {
				putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
				x = map[string]any{"harness": "claude-code", "agent_session_id": "c2"}
			}
			result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "later", "expect": x}))
			if change == "queued conversation" {
				putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
				state = queueAsks
			} else if change == "cancel" {
				eventually(t, "the earlier Enter waits", 2*time.Second, p.pty.deliveryHold.on.Load)
				result(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "window": b, "all": true}))
				state = ""
			}
			release()
			eventually(t, "the earlier text stays in the box", 3*time.Second, func() bool {
				return expectQueueState(p, state) && (state != queueWaiting || p.d.queue.draftHeld(b))
			})
			expectInput(t, p, want)
		})
	}
}

func TestExpectQueuedEnter(t *testing.T) {
	for _, change := range []string{"before Enter", "before retry", "before rest", "cancel at rest"} {
		t.Run(change, func(t *testing.T) {
			p, c := expectPane(t)
			b, sess := p.window, p.sess
			putAgent(t, sess, b, "claude-code", "", AgentStateDone)
			x := map[string]any{"harness": "claude-code", "agent_session_id": "c1"}
			var enter, retry func()
			p.d.queue.beforeSend, enter = holdUntil(t)
			p.d.queue.beforeWait, retry = holdUntil(t)
			r := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "first", "expect": x}))
			want := bracketedPasteStart + "first" + bracketedPasteEnd
			eventually(t, "the paste arrives", 2*time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			paintPane(t, p.pty, proofBox+"\r\n❯ first\r\n"+proofBox)
			if change == "before Enter" {
				putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
			}
			enter()
			if change != "before Enter" {
				want += "\r"
				eventually(t, "the first Enter arrives", time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			}
			switch change {
			case "before Enter":
			case "before retry":
				putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
			default:
				want += "\r"
			}
			retry()
			eventually(t, "the prompt stalls", 3*time.Second, func() bool { return expectQueueState(p, queueStalled) })
			if change == "before retry" {
				expectInput(t, p, want)
				return
			}
			p.pty.inputMu.Lock()
			release := sync.OnceFunc(p.pty.inputMu.Unlock)
			defer release()
			setAgentState(t, c, "work", b, "working", "", "")
			setAgentState(t, c, "work", b, "done", "", "")
			state := queueAsks
			if change == "cancel at rest" {
				eventually(t, "the last Enter waits", 2*time.Second, p.pty.deliveryHold.on.Load)
				resp := callP(c, t, "cancel-queued", map[string]any{"session": "work", "window": b, "id": r["id"]})
				if resp["error"] != nil {
					t.Errorf("could not cancel before Enter: %v", resp)
				}
				state = ""
			} else {
				putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
			}
			release()
			eventually(t, "the queue asks or cancels", 3*time.Second, func() bool { return expectQueueState(p, state) || expectQueueState(p, queueStalled) })
			expectInput(t, p, want)
			if !expectQueueState(p, state) {
				t.Errorf("wanted state %q", state)
			}
		})
	}
}

func TestExpectAnswerForNewConversation(t *testing.T) {
	for i, choice := range []string{"Type", "Drop"} {
		t.Run(choice, func(t *testing.T) {
			p, c := expectPane(t)
			d, sess, b := p.d, p.sess, p.window
			putAgent(t, sess, b, "claude-code", "c1", AgentStateDone)
			x := map[string]any{"harness": "claude-code", "agent_session_id": "c1"}
			var enter func()
			d.queue.beforeSend, enter = holdUntil(t)
			result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "first", "expect": x}))
			want := bracketedPasteStart + "first" + bracketedPasteEnd
			eventually(t, "the paste arrives", 2*time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			paintPane(t, p.pty, proofBox+"\r\n❯ first\r\n"+proofBox)
			enter()
			want += "\r\r"
			eventually(t, "the first two attempts stall", 3*time.Second, func() bool {
				return expectQueueState(p, queueStalled) && p.received() == want
			})
			rest := func() {
				setAgentState(t, c, "work", b, "working", "", "")
				setAgentState(t, c, "work", b, "done", "", "")
			}
			putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
			rest()
			var ask AttentionItem
			eventually(t, "the Inbox asks about the earlier conversation", 2*time.Second, func() bool {
				for _, it := range queuedAsks(d) {
					if it.RequestID != "" && strings.Contains(it.Summary, "conversation changed") {
						ask = it
						return true
					}
				}
				return false
			})
			if len(ask.Options) != 2 || !strings.HasPrefix(ask.Options[i], choice) || p.received() != want {
				t.Fatalf("options %v, input %q", ask.Options, p.received())
			}
			if _, _, applied, _, err := d.attention.answerAsk(ask.RequestID, ask.Options[i], "test", ""); err != nil || !applied {
				t.Fatalf("answer applied %v: %v", applied, err)
			}
			if choice == "Type" {
				want += "\r"
				eventually(t, "one Enter reaches the new conversation", 2*time.Second, func() bool {
					return expectQueueState(p, queueStalled) && p.received() == want
				})
				rest()
				eventually(t, "the queue holds further attempts", 2*time.Second, func() bool { return d.queue.draftHeld(b) })
			} else {
				eventually(t, "the queue drops the message", 2*time.Second, func() bool { return expectQueueState(p, "") })
				rest()
			}
			expectInput(t, p, want)
		})
	}
}
