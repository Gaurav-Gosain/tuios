package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/quota"
)

func TestInboxQuota(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "pane-usage" || p["quota"] != true {
			t.Fatalf("%s %v", verb, p)
		}
		return json.RawMessage(`{"quota":[{"harness":"codex","week":{"used_percent":20}}]}`), nil
	}
	if m.fetchQuota() != nil {
		t.Fatal("quota requested without agents")
	}
	m.Windows[0].AgentHarness = "codex"
	m.Windows[0].AgentState = "working"
	m.Windows[1].AgentHarness = "antigravity"
	m.Windows[1].AgentState = "idle"
	m.Width, m.Height = 80, 24
	m.OpenInbox("")
	cmd := m.fetchQuota()
	if cmd == nil {
		t.Fatal("missing request")
	}
	msg := cmd().(quotaMsg)
	if len(msg.rows) != 1 || msg.rows[0].Week.Used != 20 {
		t.Fatal(msg)
	}
	now := time.Now().Add(-2 * time.Minute)
	msg.rows[0].At = now
	msg.rows = append(msg.rows, quota.Reading{At: now, Harness: "antigravity", Model: "Gemini 4 Neon", Week: &quota.Window{Used: 85, Reset: "Dec 29 13:00"}, Short: &quota.Window{Minutes: 300, Used: 17, Reset: "Dec 22 14:00"}})
	m.Inbox.agents.quota = msg
	frame, _, _, _ := m.renderCockpit()
	for _, s := range []string{"20%", "85%"} {
		if strings.Count(frame, s) != 1 {
			t.Fatalf("ASSERTION: the usage line shows %s other than once in %s", s, frame)
		}
	}
	m.cockpitAction(quotaAction)
	frame, _, _, _ = m.renderCockpit()
	for _, s := range []string{"20% of the week", "85% of the week, resets Dec 29 13:00", "17% of 5h, resets Dec 22 14:00"} {
		if !strings.Contains(frame, s) {
			t.Fatalf("ASSERTION: the details miss %s in %s", s, frame)
		}
	}
	if strings.Count(frame, "2m ago") != 1 {
		t.Fatal(frame)
	}
}

// TestInboxAgentsTickSkipsRedundantQuotaPolls verifies that minute ticks on an
// idle agents view do not re-poll pane-usage before quotaRefreshEvery unless
// the set of local supported harnesses changes.
func TestInboxAgentsTickSkipsRedundantQuotaPolls(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	calls := 0
	m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "pane-usage" || p["quota"] != true {
			t.Fatalf("%s %v", verb, p)
		}
		calls++
		return json.RawMessage(`{"quota":[{"harness":"claude-code","week":{"used_percent":10}}]}`), nil
	}
	now := time.Unix(1_700_000_000, 0)
	m.Inbox.agents.quotaNow = func() time.Time { return now }
	m.Windows[0].AgentHarness = "claude-code"
	m.Windows[0].AgentState = "idle"
	m.OpenInbox("")

	runQuota := func() {
		if cmd := m.fetchQuota(); cmd != nil {
			_ = cmd()
		}
	}

	runQuota()
	if calls != 1 {
		t.Fatalf("initial open made %d pane-usage calls, want 1", calls)
	}
	for range 9 {
		now = now.Add(time.Minute)
		runQuota()
	}
	if calls != 1 {
		t.Fatalf("9 idle minute ticks made %d pane-usage calls, want 1", calls)
	}

	now = now.Add(time.Minute)
	runQuota()
	if calls != 2 {
		t.Fatalf("after 10 minutes made %d pane-usage calls, want 2", calls)
	}

	now = now.Add(time.Minute)
	m.Windows[1].AgentHarness = "codex"
	m.Windows[1].AgentState = "idle"
	m.Inbox.agents.listAt = agentsListKey{}
	runQuota()
	if calls != 3 {
		t.Fatalf("new harness did not refresh quota: %d calls, want 3", calls)
	}
}
