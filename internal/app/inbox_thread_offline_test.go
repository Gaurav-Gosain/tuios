package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func remoteThreadSnapshot(status string) FederationHostsMsg {
	return FederationHostsMsg{Configured: 1, Snapshot: FederationSnapshot{Hosts: []FederationHost{{
		Name: "far", Status: status,
		Sessions: []FederationSession{{Name: "work", WindowCount: 1, Agents: []FederationAgent{{
			ID: "w-9", Title: "header-fix", State: "working", Harness: "claude-code", StateAt: 1,
		}}}},
	}}}}
}

func TestRemoteThreadCutDuringFirstRead(t *testing.T) {
	for _, size := range [][2]int{{80, 30}, {200, 50}} {
		m, _ := replyOS(t)
		m.Width, m.Height = size[0], size[1]
		m.OpenInbox("")
		m.Update(remoteThreadSnapshot("up"))
		e, ok := m.cockpitAgent()
		if !ok || e.Host != "far" || !m.thread(e).loading {
			t.Fatal("the first read did not start")
		}
		screen := func() string {
			s, _, _ := m.renderInbox()
			return strings.Join(strings.Fields(ansi.Strip(s)), " ")
		}
		if !strings.Contains(screen(), "Reading...") {
			t.Fatalf("the first read is not visible at %d columns", m.Width)
		}
		m.Update(remoteThreadSnapshot("reconnecting"))
		const offline = "far is not connected"
		if !strings.Contains(screen(), offline) {
			t.Errorf("the pending read hid the offline notice at %d columns", m.Width)
		}
		m.Update(threadPageMsg{key: agentKey(e), entries: []threadEntry{{ID: "one", Kind: "text", Role: "user", Text: "Keep this text."}}})
		if s := screen(); !strings.Contains(s, offline) || !strings.Contains(s, "Keep this text.") {
			t.Errorf("the late page hid the offline notice or the cached text at %d columns:\n%s", m.Width, s)
		}
		m.Update(remoteThreadSnapshot("up"))
		if s := screen(); strings.Contains(s, offline) || !strings.Contains(s, "Keep this text.") {
			t.Errorf("the view did not recover at %d columns", m.Width)
		}
	}
}

func TestRemoteThreadRefreshBeforeFailedRead(t *testing.T) {
	m, _ := replyOS(t)
	m.Width, m.Height = 200, 50
	m.OpenInbox("")
	m.Update(remoteThreadSnapshot("up"))
	e, _ := m.cockpitAgent()
	th := m.thread(e)
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "agent-transcript" || params["window"] != e.WindowID {
			t.Fatalf("unexpected call %s for %v", verb, params)
		}
		return json.RawMessage(`{"entries":[{"id":"one","kind":"text","role":"user","text":"Fresh text."}]}`), nil
	}, func() string { return "nonce-1" })
	ts := &m.Inbox.threads
	ts.watchKey, ts.events = th.key, make(chan tea.Msg)
	m.Update(remoteThreadSnapshot("reconnecting"))
	m.Update(remoteThreadSnapshot("up"))
	m.Update(threadGrewMsg{key: th.key})
	_, cmd := m.Update(threadPageMsg{key: th.key, err: os.ErrDeadlineExceeded})
	if cmd == nil || !th.loading || th.again {
		t.Fatal("the failed read lost the refresh from the new subscription")
	}
	runMsg(t, m, cmd)
	s, _, _ := m.renderInbox()
	if !strings.Contains(ansi.Strip(s), "Fresh text.") || th.loading {
		t.Fatal("the open view did not show the refresh")
	}
}

func TestRemoteThreadNavigation(t *testing.T) {
	for _, width := range []int{79, 80, 200} {
		m, _ := replyOS(t)
		m.Width, m.Height = width, 30
		m.OpenInbox("")
		snap := remoteThreadSnapshot("up")
		sess := &snap.Snapshot.Hosts[0].Sessions[0]
		sess.Agents = append(sess.Agents, FederationAgent{ID: "w-8", Title: "second", State: "working", Harness: "claude-code", StateAt: 1})
		m.Update(snap)
		m.CockpitOpenFocus(true)
		first, _ := m.cockpitAgent()
		if !m.thread(first).loading {
			t.Fatal("no pending read")
		}
		m.CockpitEscape()
		m.InboxThreadFetch()
		if width < ckOneColumn && (!m.ShowInbox || m.threadShown()) {
			t.Fatal("Back did not return to the list")
		}
		if !m.ShowInbox {
			m.OpenInbox("")
		}
		m.InboxMove(1)
		m.CockpitOpenFocus(true)
		m.InboxThreadFetch()
		second, ok := m.cockpitAgent()
		if !ok || agentKey(second) == agentKey(first) || !m.thread(second).loading {
			t.Fatalf("the selection did not move at %d", width)
		}
		m.Update(threadPageMsg{key: agentKey(first), entries: []threadEntry{{ID: "one", Kind: "text", Role: "user", Text: "First only."}}})
		if current, _ := m.cockpitAgent(); agentKey(current) != agentKey(second) || !m.thread(second).loading || len(m.thread(second).entries) != 0 {
			t.Fatal("the old result changed the next agent")
		}
		m.CloseInbox()
		m.OpenInbox("")
		m.cockpitFocusAgent(agentKey(first))
		m.CockpitOpenFocus(true)
		m.InboxThreadFetch()
		s, _, _ := m.renderInbox()
		if !strings.Contains(ansi.Strip(s), "First only.") {
			t.Fatalf("the first agent lost its text at %d", width)
		}
	}
}

func TestRemoteThreadTimeoutAndLinkLoss(t *testing.T) {
	for _, cached := range []bool{false, true} {
		m, _ := replyOS(t)
		m.Width, m.Height = 80, 30
		m.OpenInbox("")
		m.Update(remoteThreadSnapshot("up"))
		e, _ := m.cockpitAgent()
		th := m.thread(e)
		if cached {
			m.Update(threadPageMsg{key: th.key, entries: []threadEntry{{ID: "one", Kind: "text", Role: "user", Text: "Still here."}}})
			ts := &m.Inbox.threads
			ts.watchKey, ts.events = th.key, make(chan tea.Msg)
			m.Update(threadGrewMsg{key: th.key})
			m.Update(remoteThreadSnapshot("reconnecting"))
		}
		_, cmd := m.Update(threadPageMsg{key: th.key, after: cached, err: os.ErrDeadlineExceeded})
		if cmd != nil || th.loading {
			t.Fatal("a timeout alone started another read")
		}
		if !cached {
			m.Update(remoteThreadSnapshot("reconnecting"))
		}
		s, _, _ := m.renderInbox()
		text := strings.Join(strings.Fields(ansi.Strip(s)), " ")
		if !strings.Contains(text, "far is not connected") || cached && !strings.Contains(text, "Still here.") {
			t.Errorf("the timeout hid the offline notice or text (cached %v): %s", cached, text)
		}
	}
}
