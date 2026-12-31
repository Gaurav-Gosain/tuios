package tray

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestNotificationPolicyStrictRules(t *testing.T) {
	cfg := settings.Default()
	cfg.NotifyWaiting = true
	cfg.NotifyDone = true
	cfg.NotifyFailed = true
	p := Policy{LongTaskThreshold: 10 * time.Second}

	cases := []struct {
		name string
		ev   Event
		want bool
	}{
		{"local agent needs person", Event{ID: "1", Kind: EventNeedsYou, Agent: "Tile cache"}, true},
		{"remote agent needs person", Event{ID: "2", Kind: EventNeedsYou, Host: "juniper-lab", Agent: "Index builder"}, true},
		{"long task finished", Event{ID: "3", Kind: EventTaskEnded, Agent: "Build", Duration: 45 * time.Second}, true},
		{"long task failed", Event{ID: "4", Kind: EventTaskEnded, Agent: "Build", Duration: 20 * time.Second, Failed: true}, true},
		{"short task finished", Event{ID: "5", Kind: EventTaskEnded, Agent: "Quick lint", Duration: 3 * time.Second}, false},
		{"mail between agents kind", Event{ID: "6", Kind: EventAgentMail, Agent: "Worker A", Body: "rebased"}, false},
		{"between-agents flag on needs", Event{ID: "7", Kind: EventNeedsYou, BetweenAgents: true}, false},
		{"between-agents flag on task", Event{ID: "8", Kind: EventTaskEnded, Duration: time.Minute, BetweenAgents: true}, false},
		{"human mail ignored", Event{ID: "9", Kind: EventHumanMail, Body: "note"}, false},
	}
	for _, tc := range cases {
		if got := p.ShouldNotify(tc.ev, cfg); got != tc.want {
			t.Errorf("%s: ShouldNotify = %v, want %v", tc.name, got, tc.want)
		}
	}

	cfg.NotifyWaiting = false
	if p.ShouldNotify(Event{ID: "10", Kind: EventNeedsYou}, cfg) {
		t.Error("Notified when NotifyWaiting is false")
	}
	cfg.NotifyDone = false
	if p.ShouldNotify(Event{ID: "11", Kind: EventTaskEnded, Duration: time.Minute}, cfg) {
		t.Error("Notified when NotifyDone is false")
	}
}

func TestTrayIngestDropsAgentMailAndSupportsAllStates(t *testing.T) {
	var sent []mygo.NotificationOptions
	var opened []string
	cfg := settings.Default()
	cfg.NotifyWaiting = true
	cfg.NotifyDone = true

	ctrl := New(Options{
		Settings: func() settings.Settings { return cfg },
		Send:     func(o mygo.NotificationOptions) error { sent = append(sent, o); return nil },
		OnOpen:   func(it Item) { opened = append(opened, it.ID) },
	})

	if ctrl.Ingest(Event{ID: "mail-1", Kind: EventAgentMail, Agent: "Worker", Body: "peer message"}) {
		t.Fatal("agent mail triggered notification")
	}
	if len(ctrl.Items.Peek()) != 0 || len(sent) != 0 {
		t.Fatalf("agent mail leaked into tray or notifications: items=%d sent=%d", len(ctrl.Items.Peek()), len(sent))
	}

	needEv := Event{
		ID: "need-1", Kind: EventNeedsYou, Session: "Rillmap", Agent: "Tile cache",
		Body:    "When should a tile expire?",
		Options: OptionsFromAgent([]string{"15 minutes", "1 hour", "1 day"}, false),
	}
	if !ctrl.Ingest(needEv) {
		t.Fatal("needs-you event did not notify")
	}
	if ctrl.Ingest(needEv) {
		t.Fatal("duplicate event notified twice")
	}
	if !ctrl.Ingest(Event{ID: "done-1", Kind: EventTaskEnded, Host: "juniper-lab", Session: "Juniper", Agent: "Index builder", Body: "Built 42,000 vectors.", Duration: 2*time.Minute + 14*time.Second}) {
		t.Fatal("long finished task did not notify")
	}
	if len(sent) != 2 {
		t.Fatalf("sent = %d, want 2", len(sent))
	}

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.Align(s.Center), s.Justify(s.Center), s.Padding(16))
		ctrl.View()
	}, 440, 560, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	if !tt.HasText("Tile cache") || !tt.HasText("Index builder") || !tt.HasText("juniper-lab") {
		t.Fatalf("tray view missing items: %q", tt.Texts())
	}
	if !tt.HasText("15 minutes") || !tt.HasText("1 hour") || !tt.HasText("1 day") {
		t.Fatalf("question item missing its own options: %q", tt.Texts())
	}
	if tt.HasText("Allow") || tt.HasText("Deny") {
		t.Fatalf("question item showed Allow/Deny instead of its options: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(opened) == 0 {
		t.Fatal("keyboard Enter did not open selected tray item")
	}

	ctrl.Items.Set(nil)
	tt.Frame()
	if !tt.HasText("No agents need you.") {
		t.Fatalf("missing empty tray state: %q", tt.Texts())
	}

	ctrl.Loading.Set(true)
	tt.Frame()
	if !tt.HasText("Checking agents…") {
		t.Fatalf("missing loading tray state: %q", tt.Texts())
	}
	ctrl.Loading.Set(false)
	ctrl.ErrText.Set("daemon socket closed")
	tt.Frame()
	if !tt.HasText("Could not reach the daemon") {
		t.Fatalf("missing error tray state: %q", tt.Texts())
	}
	ctrl.ErrText.Set("")

	many := make([]Event, 120)
	for i := range many {
		many[i] = Event{ID: fmt.Sprintf("e-%d", i), Kind: EventNeedsYou, Session: "Rillmap", Agent: fmt.Sprintf("Agent %d", i+1), Body: "Approve change?"}
	}
	ctrl.SetItems(many)
	tt.Frame()
	if !tt.HasText("Agent 1") {
		t.Fatalf("long tray list missing top item: %q", tt.Texts())
	}
}
