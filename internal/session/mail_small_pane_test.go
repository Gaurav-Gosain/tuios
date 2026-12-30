package session

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

const smallRule = "───────────────────────────────────────────"

const smallClaudeTop = " Claude Code team\\r\\n /letter to open\\r\\n 0 tokens\\r\\n\\r\\n" + smallRule

func newSmallClaude(t *testing.T, rows int, screen string) *mailPane {
	t.Helper()
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\nprintf '\\033[?2004h'\n"+
		"until [ \"$(stty size)\" = '"+strconv.Itoa(rows)+" 43' ]; do sleep 0.02; done\n"+
		"printf '\\033[2J\\033[H"+screen+"'\n"+proofReadLine)
	if err := p.pty.Resize(43, rows); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the agent draws its box", 5*time.Second, func() bool {
		return strings.Contains(strings.Join(p.pty.tailText(10), "\n"), smallRule)
	})
	return p
}

// TestMailLandsInASmallPane: Claude Code in a pane of 43x6 draws the top line of
// its prompt box and the row with the prompt sign, and the bottom line is below
// the screen. The mail is typed.
//
// Negative control: with cutPromptBox always false in harness, the mail waits.
func TestMailLandsInASmallPane(t *testing.T) {
	p := newSmallClaude(t, 6, smallClaudeTop+"\\r\\n❯ ")
	p.mail("The build is red.")
	eventually(t, "the agent takes its mail", 5*time.Second, func() bool {
		return strings.Contains(p.received(), "│ The build is red.") && strings.HasSuffix(p.received(), "\r")
	})
}

// TestMailWaitsInASmallPane: no mail is typed when the pane is too small to say
// that the prompt box is empty, or when the box holds text. The lead is told
// the reason and what to do.
//
// Negative control: with the Cut case taken out of mailProof, the mail is typed
// behind the row that the person wrote below the screen.
func TestMailWaitsInASmallPane(t *testing.T) {
	for _, tc := range []struct {
		name, screen string
		rows         int
		key          bool
		why          string
		advice       string
	}{
		{"typed text", smallClaudeTop + "\\r\\n❯ delete the", 6, false, mailHeldDraft, "Ask the person to send or delete the text"},
		{"no prompt sign", smallClaudeTop, 5, false, mailHeldSmall, "Make the pane larger: it needs 8 rows or more"},
		{"a person typed", smallClaudeTop + "\\r\\n❯ ", 6, true, mailHeldCut, "Make the pane larger: it needs 8 rows or more"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newSmallClaude(t, tc.rows, tc.screen)
			if tc.key {
				target, _ := findWindowState(p.sess.GetState(), p.window)
				eventually(t, "the agent is older than the slack", 10*time.Second, func() bool {
					pid, front := p.d.agentInFront(p.sess, target)
					return front && !keyBeforeStart(time.Now().Add(-queueTypingQuiet).UnixNano(), pid)
				})
				p.pty.humanKeyAt.Store(time.Now().Add(-queueTypingQuiet).UnixNano())
			}
			p.mail("ping")
			eventually(t, "the lead is told", 5*time.Second, p.toldLead(tc.why+". "+tc.advice))
			if got := p.received(); got != "" {
				t.Errorf("the agent took %q", got)
			}
			p.waiting(t)
		})
	}
}

func TestMailRetriesAfterResizeBeforeRedraw(t *testing.T) {
	p := newSmallClaude(t, 5, smallClaudeTop)
	p.d.queue.quiet = 500 * time.Millisecond
	p.mail("The build is red.")
	eventually(t, "the lead is told the pane is too small", 5*time.Second, p.toldLead(mailHeldSmall))
	if err := p.pty.Resize(43, 24); err != nil {
		t.Fatal(err)
	}
	p.d.deliverQueued(p.window)
	eventually(t, "the pane grew but the prompt box is still missing", 5*time.Second, func() bool {
		q := &p.d.queue
		q.mu.Lock()
		defer q.mu.Unlock()
		pq := q.panes[p.window]
		return pq != nil && len(pq.entries) == 1 && pq.entries[0].told && pq.entries[0].waits == mailHeldBox
	})
	paintPane(t, p.pty, proofBox+"\r\n❯\r\n"+proofBox)
	eventually(t, "the agent takes its mail after the redraw", 10*time.Second, func() bool {
		got := p.received()
		return strings.Contains(got, "│ The build is red.") && strings.HasSuffix(got, "\r")
	})
}

func TestInputExplainsMissingBoxInSmallTile(t *testing.T) {
	p := newSmallClaude(t, 9, smallClaudeTop)
	for _, use := range []inputUse{inputAsk, inputKeys} {
		_, err := p.d.agentTyping(&connState{paneOnly: true}, p.sess, p.window, use, false)
		if err == nil || err.Code != ErrVerbAgentBlocked || !strings.Contains(err.Message, "too small") || !strings.Contains(err.Message, "larger") {
			t.Errorf("input %v: expected a size warning and advice, got %v", use, err)
		}
	}
	if got := p.received(); got != "" {
		t.Fatalf("unexpected input %q", got)
	}
}
