package session

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCheckedSendIgnoresAnEarlierTurn(t *testing.T) {
	for _, state := range []AgentState{AgentStateDone, AgentStateIdle} {
		t.Run(state.Name(), func(t *testing.T) {
			p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
			p.d.promptStallOverride = 350 * time.Millisecond
			release := sync.OnceFunc(p.pty.deliveryHold.take())
			defer release()
			params := mustJSON(map[string]any{"session": "proof", "window": p.window, "text": "next", "submit": true, "wait": true})
			finished := make(chan *verbError, 1)
			go func() {
				_, err := p.d.verbSendText(&connState{}, params)
				finished <- err
			}()
			eventually(t, "the sender is waiting for the hold", time.Second, func() bool {
				return len(p.d.queue.sent.typedInto(p.window)) == 1
			})
			report := func(next AgentState) {
				t.Helper()
				if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: next, Source: AgentSourceReport, Harness: "codex"}); err != nil || !ok {
					t.Fatalf("%s: %v %v", next.Name(), ok, err)
				}
			}
			report(AgentStateWorking)
			report(AgentStateDone)
			if state == AgentStateIdle {
				report(AgentStateIdle)
			}
			release()
			eventually(t, "the pane swallowed Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
			paintPane(t, p.pty, "› next\r\n  ? for shortcuts")
			if err := <-finished; err == nil || err.Code != ErrVerbPromptStalled || !strings.Contains(err.Message, "contains text") {
				t.Fatalf("the previous turn confirmed the new draft: %v", err)
			}
		})
	}
}

func TestDraftRedrawAfterEnter(t *testing.T) {
	for _, tc := range []struct{ name, id, empty, draft string }{
		{"partial", "crush", ">\r\n:::\r\n / or ctrl+p commands", "> next\r\n:::\r\n / or ctrl+p commands"},
		{"literal", "crush", ">\r\n:::\r\n / or ctrl+p commands", "> Ready!\r\n:::\r\n / or ctrl+p commands"},
		{"missing", "codex", "›\r\n  ? for shortcuts", "› next\r\n  ? for shortcuts"},
		{"output", "crush", "> Ready!\r\n:::\r\n / or ctrl+p commands", "> next\r\n:::\r\n / or ctrl+p commands"},
		{"detector", "codex", "›\r\n  ? for shortcuts", "› next\r\n  ? for shortcuts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := recordedAgent(t, tc.id)
			p.d.promptStallOverride = 350 * time.Millisecond
			paintPane(t, p.pty, tc.empty)
			if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: tc.id}); err != nil || !ok {
				t.Fatalf("idle: %v %v", ok, err)
			}
			text := "next"
			if tc.name == "literal" {
				text = "Ready!"
			}
			params := mustJSON(map[string]any{"session": "proof", "window": p.window, "text": text, "submit": true, "wait": true})
			finished := make(chan *verbError, 1)
			go func() {
				_, err := p.d.verbSendText(&connState{}, params)
				finished <- err
			}()
			eventually(t, "the pane swallowed Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
			switch tc.name {
			case "partial":
				paintPane(t, p.pty, "> next")
			case "missing":
				paintPane(t, p.pty, "redrawing")
			default:
				paintPane(t, p.pty, tc.draft)
			}
			if tc.name == "detector" || tc.name == "missing" {
				if err := p.sess.mutateState(func(st *SessionState) error {
					i, err := findWindowStateIndex(st.Windows, p.window)
					if err != nil {
						return err
					}
					st.Windows[i].AgentState, st.Windows[i].AgentStateAt = AgentStateWorking, time.Now().UnixNano()
					claim := p.sess.agentClaims[p.window]
					claim.source = AgentSourceDetect
					p.sess.setAgentClaim(p.window, claim)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "partial" || tc.name == "missing" {
				time.Sleep(2 * promptGatePoll)
				paintPane(t, p.pty, tc.draft)
			}
			if err := <-finished; err == nil || err.Code != ErrVerbPromptStalled || !strings.Contains(err.Message, "contains text") {
				t.Fatalf("a redraw confirmed the draft: %v", err)
			}
			if tc.name == "literal" {
				before := p.received()
				if why, _ := p.d.mailProof(p.sess, p.window); why != mailHeldDraft {
					t.Errorf("mail over the stalled draft: %q", why)
				}
				_, err := p.d.verbSendText(&connState{}, mustJSON(map[string]any{
					"session": "proof", "window": p.window, "text": "work", "submit": true, "wait": true,
				}))
				if err == nil || err.Code != ErrVerbAgentBlocked || p.received() != before {
					t.Errorf("second send over the stalled draft: %q %v", p.received(), err)
				}
				paintPane(t, p.pty, tc.empty)
				if why, _ := p.d.mailProof(p.sess, p.window); why != "" {
					t.Errorf("mail after clearing the draft: %q", why)
				}
			}
		})
	}
}

func TestMailDraftRedrawAfterEnter(t *testing.T) {
	p := recordedAgent(t, "crush")
	p.d.promptStallOverride = 300 * time.Millisecond
	paintPane(t, p.pty, "> Ready!\r\n:::\r\n / or ctrl+p commands")
	if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "crush"}); err != nil || !ok {
		t.Fatalf("idle: %v %v", ok, err)
	}
	p.mail("still unread")
	eventually(t, "the pane swallowed Enter", 2*time.Second, func() bool { return strings.HasSuffix(p.received(), "\r") })
	paintPane(t, p.pty, "> You have 1 unread tuios message.")
	time.Sleep(2 * promptGatePoll)
	paintPane(t, p.pty, "> You have 1 unread tuios message.\r\n:::\r\n / or ctrl+p commands")
	eventually(t, "the queue settled", 2*time.Second, func() bool {
		q := &p.d.queue
		q.mu.Lock()
		defer q.mu.Unlock()
		pq := q.panes[p.window]
		return pq == nil || len(pq.entries) == 0 || pq.entries[0].state == queueStalled
	})
	p.waiting(t)
	if n := strings.Count(p.received(), "\r"); n != 1 {
		t.Errorf("sent Enter %d times", n)
	}
}

func TestWorkingLaunchStillTakesItsPrompt(t *testing.T) {
	p := newMailPane(t, "codex", "codex", submitCodexBox+proofReadLine)
	p.d.promptStallOverride = 100 * time.Millisecond
	if _, ok, err := p.sess.ApplyAgentReport(p.window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil || !ok {
		t.Fatalf("working: %v %v", ok, err)
	}
	status, note, _ := p.d.typeFirstPrompt(p.sess, p.window, "codex", "start")
	if status != PromptSent {
		t.Fatalf("the launch returned %s: %s", status, note)
	}
	eventually(t, "the launch typed once", time.Second, func() bool {
		return p.received() == bracketedPasteStart+"start"+bracketedPasteEnd+"\r"
	})
}
