package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestThreadProbeActions(t *testing.T) {
	for _, size := range [][2]int{{80, 30}, {200, 50}} {
		m, q := replyOS(t)
		m.Width, m.Height = size[0], size[1]
		m.Update(remoteThreadSnapshot("up"))
		var hosts []string
		start := time.Now()
		m.SetInboxVerbCaller(func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
			if verb == "retry-host" {
				host, _ := params["probe"].(string)
				t.Logf("%d columns: probe %q at %s", m.Width, host, time.Since(start))
				hosts = append(hosts, host)
				return nil, nil
			}
			return q.call(verb, params, timeout)
		}, func() string { return "nonce-1" })
		m.OpenInbox("")
		runThreadCommands(m.InboxThreadFetch())
		if len(hosts) != 1 || hosts[0] != "far" {
			t.Errorf("open checks %v", hosts)
		}
		for range 3 {
			m.renderInbox()
			runThreadCommands(m.InboxThreadFetch())
			runThreadCommands(m.threadFetchOnNews())
		}
		if len(hosts) != 1 {
			t.Errorf("repaint or automatic fetch changed probe count to %d", len(hosts))
		}
		cmd, handled := m.CockpitKey("inbox_refresh")
		runThreadCommands(cmd)
		if !handled || len(hosts) != 2 || hosts[1] != "far" {
			t.Errorf("manual refresh checks %v", hosts)
		}
		m.CloseInbox()
		runThreadCommands(m.InboxThreadFetch())
	}
}

func runThreadCommands(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			runThreadCommands(c)
		}
	}
}

func TestThreadProbeLocal(t *testing.T) {
	m, q := replyOS(t)
	m.Width, m.Height = 80, 30
	m.Windows[1].AgentState, m.Windows[1].AgentHarness = "working", "codex"
	m.OpenInbox("")
	runThreadCommands(m.InboxThreadFetch())
	runThreadCommands(m.refreshThread())
	if _, ok := q.last("agent-transcript"); !ok {
		t.Fatal("no local page request")
	}
	if _, ok := q.last("retry-host"); ok {
		t.Fatal("local thread checked a remote link")
	}
}

func TestThreadProbeSwitch(t *testing.T) {
	m, q := replyOS(t)
	m.Width, m.Height = 79, 30
	snap := remoteThreadSnapshot("up")
	next := remoteThreadSnapshot("up").Snapshot.Hosts[0]
	next.Name = "next"
	snap.Snapshot.Hosts = append(snap.Snapshot.Hosts, next)
	m.Update(snap)
	m.OpenInbox("")
	runThreadCommands(m.CockpitOpenFocus(true))
	first, ok := m.cockpitAgent()
	if !ok {
		t.Fatal("missing first agent")
	}
	ts := &m.Inbox.threads
	old := make(chan tea.Msg)
	ts.watchKey, ts.events = agentKey(first), old
	stopped := false
	ts.stop = func() { stopped = true }
	m.CockpitEscape()
	runThreadCommands(m.InboxThreadFetch())
	if !stopped || ts.events != nil || ts.probe || m.threadShown() {
		t.Fatal("Back retained the open thread")
	}
	m.InboxMove(1)
	runThreadCommands(m.CockpitOpenFocus(true))
	second, ok := m.cockpitAgent()
	if !ok || second.Host == first.Host {
		t.Fatal("the target did not change")
	}
	m.CloseInbox()
	m.OpenInbox("")
	m.cockpitFocusAgent(agentKey(first))
	runThreadCommands(m.CockpitOpenFocus(true))
	cur := make(chan tea.Msg)
	ts.watchKey, ts.events = agentKey(first), cur
	m.Update(threadWatchEnded{key: ts.watchKey, events: old})
	m.Update(threadGrewMsg{key: agentKey(first), events: old})
	if ts.events != cur || m.thread(first).again {
		t.Fatal("an old subscription changed the reopened thread")
	}
	var hosts []any
	for _, c := range q.calls {
		if c.verb == "retry-host" {
			hosts = append(hosts, c.params["probe"])
		}
	}
	if len(hosts) != 3 || hosts[0] != first.Host || hosts[1] != second.Host || hosts[2] != first.Host {
		t.Fatalf("wrong probe targets %v", hosts)
	}
	m.CloseInbox()
}

func TestThreadProbeLateSnapshot(t *testing.T) {
	m, _ := replyOS(t)
	m.Width, m.Height = 200, 50
	m.OpenInbox("")
	cached := cachedThreadHostsMsg{m.Inbox.threads.openGen, remoteThreadSnapshot("up").Snapshot.Hosts}
	m.CloseInbox()
	m.Update(cached)
	m.OpenInbox("")
	m.Update(cached)
	if len(m.FederationHosts) > 0 {
		t.Fatal("a closed view replaced the current hosts")
	}
	cached.openGen = m.Inbox.threads.openGen
	m.Update(remoteThreadSnapshot("reconnecting"))
	m.Update(cached)
	if !m.ckLinkDown("far") {
		t.Fatal("the cached lookup revived the lost host")
	}
}

func TestThreadProbeAutomatic(t *testing.T) {
	m, q := replyOS(t)
	m.Width, m.Height = 80, 30
	m.Update(remoteThreadSnapshot("up"))
	m.openInbox("", "", false)
	runThreadCommands(m.InboxThreadFetch())
	m.Update(remoteThreadSnapshot("reconnecting"))
	m.Update(remoteThreadSnapshot("up"))
	runThreadCommands(m.InboxThreadFetch())
	if _, ok := q.last("retry-host"); ok {
		t.Fatal("a restored view or automatic refresh requested a ping")
	}
}

func TestThreadProbeKeepsSubscription(t *testing.T) {
	m, q := replyOS(t)
	m.Width, m.Height = 200, 50
	m.Update(remoteThreadSnapshot("up"))
	m.OpenInbox("")
	runThreadCommands(m.InboxThreadFetch())
	e, _ := m.cockpitAgent()
	key := agentKey(e)
	m.Update(threadPageMsg{key: key, cursor: "tail", entries: []threadEntry{{ID: "one", Kind: "text", Role: "user", Text: "Keep this text."}}})
	ts := &m.Inbox.threads
	events := make(chan tea.Msg)
	ts.watchKey, ts.events = key, events
	runThreadCommands(m.refreshThread())
	if params, ok := q.last("agent-transcript"); !ok || params["after"] != "tail" {
		t.Fatal("refresh did not read from the cursor")
	}
	m.Update(threadPageMsg{key: key, after: true, err: os.ErrDeadlineExceeded})
	for _, status := range []string{"up", "reconnecting", "up"} {
		m.Update(remoteThreadSnapshot(status))
		screen, _, _ := m.renderInbox()
		if !strings.Contains(screen, "Keep this text.") || (status == "up" && strings.Contains(screen, "far is not connected")) {
			t.Fatalf("a late timeout hid cached text or changed the status while %s", status)
		}
	}
	if ts.events != events || ts.watchKey != key {
		t.Fatal("recovery replaced the open subscription")
	}
	m.CloseInbox()
}
