package input

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/adrg/xdg"
	"github.com/charmbracelet/x/ansi"
)

func TestAgentsMapNumberDuringBulkSelection(t *testing.T) {
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	xdg.Reload()
	o := inboxInputOS(t)
	o.Width, o.Height = 160, 45
	o.SessionName = "local"
	o.IsDaemonSession = true
	for _, w := range o.Windows {
		w.AgentHarness = "codex"
		w.AgentState = "needs_input"
		w.CustomName = "Agent " + w.ID
	}
	o.Inbox.Items = []session.AttentionItem{
		{ID: "1", Kind: session.AttentionApproval, RequestID: "build", Summary: "Run tests?", Session: "local", Window: "a", Options: []string{session.ApprovalOnce, session.ApprovalDeny}, Since: 1},
		{ID: "2", Kind: session.AttentionAsk, RequestID: "color", Summary: "Choose a color", Session: "local", Window: "b", Options: []string{"Ice", "Amber", "Green"}, Since: 2},
	}
	called := false
	o.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		t.Logf("Key 3 calls %s for %s with %v", verb, params["request_id"], params["decision"])
		called = verb == "reply-approval" && params["request_id"] == "build" && params["decision"] == session.ApprovalDeny
		return json.RawMessage(`{"applied":true}`), nil
	}, func() string { return "attached" })
	o.OpenInboxOn("1")
	o.InboxAgentsToggleMark()
	o.CockpitToggleMap()
	o.CockpitSync()
	if o.Inbox.SelectedID != "2" || o.InboxAgentsMarks() != 1 {
		t.Fatalf("Selected %s with %d marks", o.Inbox.SelectedID, o.InboxAgentsMarks())
	}
	frame := ansi.Strip(o.View().Content)
	for _, s := range strings.Split(frame, "\n") {
		if strings.Contains(s, "Green") || strings.Contains(s, "reject") {
			t.Log(strings.TrimSpace(s))
		}
	}
	pressRun(t, o, "3")
	if !called {
		t.Fatal("Expected bulk rejection")
	}
	if strings.Contains(frame, "3  Green") {
		t.Error("The question offers 3 as an answer")
	}
}
