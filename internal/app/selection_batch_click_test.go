package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestReturnInboxBatchClick(t *testing.T) {
	row := func(id string) session.AttentionItem {
		it := item(id, session.AttentionResume, "here", "w"+id, "", 10)
		it.Name, it.Batch, it.Ended = id, "work", "finished"
		return it
	}
	a, b, c := row("Ash"), row("Birch"), row("Cedar")
	for _, tc := range []struct {
		name                                string
		start                               string
		useButton, move, repaint, unchanged bool
		wantKey                             string
		wantWarning                         bool
	}{
		{"old-row", "b:work", false, false, false, false, "", false},
		{"old-row-from-child", "i:Ash", false, false, false, false, "i:Ash", false},
		{"unchanged-row", "i:Ash", false, false, false, true, "b:work", false},
		{"new-row", "b:work", false, false, true, false, "b:work", false},
		{"old-button", "b:work", true, false, false, false, "", false},
		{"old-button-after-down", "b:work", true, true, false, false, "b:work", false},
		{"unchanged-button", "b:work", true, false, false, true, "b:work", true},
		{"new-button-after-down", "b:work", true, true, true, false, "b:work", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 108, 26
			if m.DaemonClient != nil || m.Inbox.call != nil {
				t.Fatal("disconnected view required")
			}
			snapshot := func(items ...session.AttentionItem) { m.applyInboxSnapshot(InboxSnapshotMsg{Items: items}) }
			snapshot(a, b)
			m.OpenInbox("")
			if !m.cockpitSelectKey(tc.start) {
				t.Fatal(tc.start)
			}
			m.renderInbox()
			if tc.unchanged {
				snapshot(b, a)
			} else {
				snapshot(a, c)
			}
			if tc.move {
				m.CockpitMove(1)
			}
			if tc.repaint {
				m.renderInbox()
			}
			for _, h := range m.Inbox.ck.hits {
				if tc.useButton && (h.kind != ckHitAction || h.action != "dismiss") || !tc.useButton && (h.kind != ckHitRow || h.key != "b:work") {
					continue
				}
				n := len(m.Notifications)
				cmd, ok := m.CockpitClick(h.x0+2, h.y0)
				if !ok || cmd != nil {
					t.Fatal("unexpected command or unhandled click")
				}
				m.CockpitSync()
				warning := len(m.Notifications) > n
				var ids []string
				for _, it := range m.selectedBatch() {
					ids = append(ids, it.ID)
				}
				frame, _, _ := m.renderInbox()
				t.Logf("start=%q end=%q members=%q disconnected=%t", tc.start, m.Inbox.ck.key, ids, warning)
				if m.Inbox.ck.key != tc.wantKey || warning != tc.wantWarning || tc.wantKey == "" && !strings.Contains(ansi.Strip(frame), "Choose a row") {
					t.Errorf("want cursor %q and disconnected warning %v", tc.wantKey, tc.wantWarning)
				}
				return
			}
			t.Fatal("missing hit")
		})
	}
}
