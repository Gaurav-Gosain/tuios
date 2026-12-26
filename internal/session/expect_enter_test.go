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

func TestExpectPriorEnter(t *testing.T) {
	for _, change := range []string{"cancel", "earlier conversation", "unknown earlier conversation", "queued conversation"} {
		t.Run(change, func(t *testing.T) {
			p, c := expectPane(t)
			b, sess := p.window, p.sess
			id := "c1"
			if change == "unknown earlier conversation" {
				id = ""
			}
			putAgent(t, sess, b, "claude-code", id, AgentStateDone)
			x := map[string]any{"harness": "claude-code", "agent_session_id": "c1"}
			result(t, callP(c, t, "send-text", map[string]any{"session": "work", "window": b, "text": "earlier", "expect": x}))
			eventually(t, "the earlier write arrives", time.Second, func() bool { return p.received() == "earlier" })
			paintPane(t, p.pty, proofBox+"\r\n❯ earlier\r\n"+proofBox)
			p.pty.inputMu.Lock()
			release := sync.OnceFunc(p.pty.inputMu.Unlock)
			defer release()
			state := queueWaiting
			if change == "earlier conversation" || change == "unknown earlier conversation" {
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
			expectInput(t, p, "earlier")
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
			r := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "first", "expect": x}))
			want := bracketedPasteStart + "first" + bracketedPasteEnd
			eventually(t, "the paste arrives", 2*time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			paintPane(t, p.pty, proofBox+"\r\n❯ first\r\n"+proofBox)
			if change != "before Enter" {
				want += "\r"
				eventually(t, "the first Enter arrives", time.Second, func() bool { return strings.HasPrefix(p.received(), want) })
			}
			switch change {
			case "before Enter", "before retry":
				putAgent(t, sess, b, "claude-code", "c2", AgentStateDone)
			default:
				want += "\r"
			}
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
