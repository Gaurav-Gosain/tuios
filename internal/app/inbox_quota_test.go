package app

import (
	"context"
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
// idle agents view do not re-poll pane-usage before the cache expires unless
// the set of local supported harnesses changes.
func TestInboxAgentsTickSkipsRedundantQuotaPolls(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	calls := 0
	m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "pane-usage" || p["quota"] != true {
			t.Fatalf("%s %v", verb, p)
		}
		calls++
		return json.RawMessage(`{"quota":[{"harness":"claude-code","week":{"used_percent":10}}],"quota_refresh_seconds":600}`), nil
	}
	now := time.Unix(1_700_000_000, 0)
	m.Inbox.agents.quotaNow = func() time.Time { return now }
	m.Windows[0].AgentHarness = "claude-code"
	m.Windows[0].AgentState = "idle"
	m.OpenInbox("")

	runQuota := func() {
		if cmd := m.fetchQuota(); cmd != nil {
			m.Update(cmd())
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

func TestInboxQuotaRefreshAfterFailureAndCachedReading(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	now := time.Unix(1_700_000_000, 0)
	m.Inbox.agents.quotaNow = func() time.Time { return now }
	m.Windows[0].AgentHarness = "codex"
	m.Windows[0].AgentState = "idle"
	m.OpenInbox("")
	calls := 0
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		calls++
		switch calls {
		case 1:
			return nil, context.DeadlineExceeded
		case 2:
			return json.RawMessage(`{"quota":[{"harness":"codex","week":{"used_percent":20},"age_seconds":540,"read_at":"2023-11-14T22:05:20Z"}],"quota_refresh_seconds":60}`), nil
		default:
			return json.RawMessage(`{"quota":[{"harness":"codex","week":{"used_percent":30},"read_at":"2023-11-14T22:15:20Z"}],"quota_refresh_seconds":600}`), nil
		}
	}
	for i := range 3 {
		cmd := m.fetchQuota()
		if cmd == nil {
			t.Fatalf("the usage line skipped request %d", i+1)
		}
		if msg := cmd(); msg != nil {
			m.Update(msg)
		}
		now = now.Add(time.Minute)
	}
	frame, _, _, _ := m.renderCockpit()
	if !strings.Contains(frame, "30%") {
		t.Fatal(frame)
	}
}

func TestInboxQuotaByHost(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	a := &m.Inbox.agents
	a.inFrame = true
	a.listAt.built = true
	a.list = []sidebarAgentEntry{{Harness: "codex"}, {Host: "lab", Harness: "codex"}, {Host: "lab", Harness: "codex"}}
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"quota":[{"host":"wrong","harness":"codex","week":{"used_percent":20},"read_at":"2026-12-24T00:00:00Z"}]}`), nil
	}
	a.quota = m.fetchQuota()().(quotaMsg)
	items := m.quotaItems(time.Now())
	if len(items) != 3 || items[0].label != "lab Codex" || items[1].label != "local Codex" {
		t.Fatal(items)
	}
}

func TestQuotaNarrowReset(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 54, 24
	now := time.Now()
	m.Inbox.agents.quotaNow = func() time.Time { return now }
	m.Windows[0].AgentHarness = "codex"
	m.Windows[0].AgentState = "idle"
	m.OpenInbox("")
	m.Inbox.agents.quota.rows = []quota.Reading{{Host: "local", Harness: "codex", At: now.Add(-2 * time.Minute), Week: &quota.Window{Used: 58, Minutes: 10080, Reset: now.Add(time.Second).Format(time.RFC3339)}}}
	frame, _, _, _ := m.renderCockpit()
	if !strings.Contains(frame, "58%") || !strings.Contains(frame, "old") {
		t.Errorf("missing age: %s", frame)
	}
	m.cockpitAction(quotaAction)
	now = now.Add(time.Minute)
	m.cockpitTouch()
	frame, _, _, _ = m.renderCockpit()
	if strings.Contains(frame, "58%") || !strings.Contains(frame, "reset") || !strings.Contains(frame, "no new reading") {
		t.Errorf("expired reading: %s", frame)
	}
}

func TestQuotaResetLine(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	m.Windows[0].AgentHarness = "codex"
	m.Windows[0].AgentState = "idle"
	m.OpenInbox("")
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"quota":[{"harness":"codex","week":{"used_percent":0,"window_minutes":10080},"early_reset":10080,"read_at":"` + time.Now().Format(time.RFC3339) + `"}]}`), nil
	}
	m.Update(m.fetchQuota()())
	frame, _, _, _ := m.renderCockpit()
	if strings.Count(frame, "Codex was reset: 0% of the week used") != 1 {
		t.Fatalf("reset missing: %s", frame)
	}
}

func TestQuotaPollOnlyWhenVisible(t *testing.T) {
	for _, tc := range []struct {
		width, height  int
		board, visible bool
	}{{48, 24, false, false}, {80, 12, false, false}, {160, 40, true, false}, {80, 24, false, true}} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = tc.width, tc.height
		m.Windows[0].AgentHarness, m.Windows[0].AgentState = "codex", "idle"
		m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) { return nil, nil }
		m.OpenInbox("")
		m.Inbox.ck.board = tc.board
		gen := m.Inbox.agents.quotaGen
		m.InboxAgentsTick()
		if (m.Inbox.agents.quotaGen != gen) != tc.visible {
			t.Errorf("poll at %+v: generation %d to %d", tc, gen, m.Inbox.agents.quotaGen)
		}
		m.CloseInbox()
	}
}

func TestQuotaOtherLimitAfterReset(t *testing.T) {
	for _, width := range []int{54, 120} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = width, 24
		m.Windows[0].AgentHarness, m.Windows[0].AgentState = "codex", "idle"
		m.Windows[1].AgentHarness, m.Windows[1].AgentState = "antigravity", "idle"
		m.OpenInbox("")
		now := time.Now()
		m.Inbox.agents.quota.rows = []quota.Reading{
			{Host: "local", Harness: "codex", Model: strings.Repeat("spark", 12), At: now, Week: &quota.Window{Minutes: 10080}, Short: &quota.Window{Minutes: 300, Used: 99}, EarlyReset: 10080},
			{Host: "local", Harness: "antigravity", Model: "Gemini", At: now, Week: &quota.Window{Minutes: 10080, Used: 82}},
			{Host: "local", Harness: "codex", At: now.Add(-2 * time.Minute), Unverified: true, Week: &quota.Window{Minutes: 10080, Used: 58}},
		}
		frame, _, _, _ := m.renderCockpit()
		for _, text := range []string{"reset", "99%", "82%", "58%", "unverified", "old"} {
			if !strings.Contains(frame, text) {
				t.Fatalf("missing %q at %d columns: %s", text, width, frame)
			}
		}
		m.cockpitAction(quotaAction)
		frame, _, _, _ = m.renderCockpit()
		if !strings.Contains(frame, "was reset") || !strings.Contains(frame, "99% of 5h") || !strings.Contains(frame, "unverified") {
			t.Fatal(frame)
		}
	}
}
