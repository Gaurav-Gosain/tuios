package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestCockpitAnswersOnlyWhatItShowed: in the cockpit a answers the approval
// the selected agent waits on, as the person, and only once its card has
// shown it whole for the settle time. A key that lands before the card was
// drawn, or too soon after, sends nothing. It is the Inbox's rule, and the
// letters must not be a way around it.
func TestCockpitAnswersOnlyWhatItShowed(t *testing.T) {
	m, q := replyOS(t)
	m.Windows[1].AgentState, m.Windows[1].AgentHarness = "needs_input", "claude-code"
	held := heldApproval("7", "r7", session.ApprovalOnce, session.ApprovalDeny)
	held.Session, held.Window = "here", "w-2"
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{held}})
	m.OpenInbox("")
	e, ok := m.cockpitAgent()
	if !ok || e.WindowID != "w-2" {
		t.Fatalf("the agent waiting on you is not selected: %+v", e)
	}

	if cmd, _ := letterEnter(m, "a"); cmd != nil {
		runMsg(t, m, cmd)
	}
	if _, sent := q.last("reply-approval"); sent {
		t.Fatal("an approval the thread never showed was answered")
	}

	m.renderInbox()
	if cmd, _ := letterEnter(m, "a"); cmd != nil {
		runMsg(t, m, cmd)
	}
	if _, sent := q.last("reply-approval"); sent {
		t.Fatal("an approval drawn a moment ago was answered")
	}

	m.Inbox.shown.since = time.Now().Add(-time.Second)
	cmd, _ := letterEnter(m, "a")
	if cmd == nil {
		t.Fatalf("a settled approval was not answered: %q", lastNotice(m).Message)
	}
	cmd()
	p, sent := q.last("reply-approval")
	if !sent || p["request_id"] != "r7" || p["decision"] != session.ApprovalOnce || p["human_nonce"] != "nonce-1" {
		t.Fatalf("reply-approval = %v (sent %v)", p, sent)
	}
}

// TestCockpitTabStepBeforeTheTranscriptAnswer: ] pressed before the daemon
// says whether it has a transcript for the pane lands where it will stay.
// The Changes tab used to be drawn until the daemon said there was no file,
// so a ] in that window picked Changes, and the tab then went away and left
// the focus on Thread instead of Checkpoints.
func TestCockpitTabStepBeforeTheTranscriptAnswer(t *testing.T) {
	m, _ := replyOS(t)
	m.Windows[1].AgentState, m.Windows[1].AgentHarness = "working", "codex"
	m.Width, m.Height = 100, 30
	m.OpenInbox("")
	e, ok := m.cockpitAgent()
	if !ok || e.WindowID != "w-2" {
		t.Fatalf("the agent is not selected: %+v", e)
	}
	_ = m.InboxThreadFetch()
	m.CockpitTab(1)
	m.Update(threadPageMsg{key: agentKey(e), err: &session.VerbCallError{Code: session.ErrVerbNoTranscript}})
	r, _ := m.cockpitSelected()
	if got, tabs := m.cockpitTab(), m.cockpitTabs(e, r); got != "Checkpoints" {
		t.Fatalf("] before the answer left the focus on %q, tabs %v", got, tabs)
	}
}

// TestAThreadIsReadWhenTheAgentComesLate: the agents view opens before the
// list of the other machines is here. The conversation of the agent that then
// comes is read with no key press.
func TestAThreadIsReadWhenTheAgentComesLate(t *testing.T) {
	m, _ := replyOS(t)
	m.Width, m.Height = 200, 80
	m.OpenInbox("")
	_ = m.InboxThreadFetch()
	if e, ok := m.cockpitAgent(); ok {
		t.Fatalf("an agent is selected before one came: %+v", e)
	}
	m.Update(FederationHostsMsg{Configured: 1, Snapshot: FederationSnapshot{Hosts: []FederationHost{{
		Name: "far", Status: "up",
		Sessions: []FederationSession{{Name: "work", WindowCount: 1, Agents: []FederationAgent{{ID: "w-9", Title: "header-fix", State: "working", Harness: "claude-code", StateAt: 1}}}},
	}}}})
	e, ok := m.cockpitAgent()
	if !ok || e.Host != "far" {
		t.Fatalf("the far agent is not selected: %+v", e)
	}
	if th := m.Inbox.threads.byKey[agentKey(e)]; th == nil || !th.loading {
		t.Fatalf("nothing reads the conversation of the agent: %+v", th)
	}
}
