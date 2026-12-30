package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestInboxResumeDrawnScope(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)
	m := newNarrowOS(t, 46, 29)
	m.ShowInbox, m.Inbox.Live = true, true
	a := session.AttentionItem{ID: "oak", Name: "Oak", Kind: session.AttentionResume, Batch: "pages", Session: "local", Window: "a", Ended: "finished", Since: 1}
	b := a
	b.ID, b.Name, b.Window, b.Since = "pine", "Pine", "b", 2
	refresh := func(items ...session.AttentionItem) {
		m.Inbox.Items = items
		m.Inbox.Gen++
		m.clampInboxSelection()
	}
	draw := func(label string) ckHit {
		t.Helper()
		frame, top, _, _ := m.renderCockpit()
		for _, h := range m.Inbox.ck.hits {
			if h.kind == ckHitAction && h.action == "resume" {
				text := ansi.Cut(strings.Split(ansi.Strip(frame), "\n")[h.y0-top], h.x0, h.x1)
				if got := strings.Join(strings.Fields(text), " "); !strings.HasSuffix(got, " "+label) {
					t.Fatalf("Expected %q in %q", label, got)
				}
				return h
			}
		}
		t.Fatalf("Missing button %q", label)
		return ckHit{}
	}
	click := func(h ckHit) bool {
		t.Helper()
		n := len(m.Notifications)
		if cmd, handled := m.CockpitClick((h.x0+h.x1)/2, h.y0); cmd != nil || !handled {
			t.Fatal("Unexpected click result")
		}
		return len(m.Notifications) > n
	}
	refresh(a)
	m.renderCockpit()
	if !m.cockpitSelectKey("i:oak") {
		t.Fatal("Missing Oak")
	}
	m.CockpitOpenFocus(true)
	old := draw("Resume")
	refresh(a, b)
	if cmd, ok := m.CockpitKey(config.ActionInboxUp); !ok || cmd != nil || m.Inbox.ck.key != "b:pages" {
		t.Fatal("Up did not select the group")
	}
	if click(old) {
		t.Error("The old Resume button reached the group")
	}
	if !click(draw("Resume all")) {
		t.Fatal("The new group button did not reach the local client check")
	}
}
