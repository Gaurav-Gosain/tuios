package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestReturnInboxChooseDown(t *testing.T) {
	a := item("Ash", session.AttentionNotice, "here", "w1", "Ready", 1)
	b := item("Birch", session.AttentionNotice, "here", "w2", "Ready", 2)
	c := item("Cedar", session.AttentionNotice, "here", "w3", "Ready", 3)
	a.Name, b.Name, c.Name = a.ID, b.ID, c.ID
	for _, mode := range []string{"list", "detail", "old-click", "narrow", "zoom", "kept-detail"} {
		t.Run(mode, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 108, 26
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b, c}})
			m.OpenInboxOn(a.ID)
			if mode == "narrow" {
				m.Width, m.Height = 48, 22
				m.Inbox.threads.open = true
				m.cockpitTouch()
			}
			m.renderInbox()
			if m.DaemonClient != nil || m.Inbox.call != nil {
				t.Fatal("disconnected view required")
			}
			var button ckHit
			for _, h := range m.Inbox.ck.hits {
				if h.kind == ckHitAction && h.action == "dismiss" {
					button = h
				}
			}
			if button.action == "" {
				t.Fatal("missing button")
			}
			if mode != "list" && mode != "old-click" {
				m.cockpitFocusRegionAt(button.x0, button.y0)
				if mode == "zoom" {
					m.Inbox.ck.zoom = true
					m.cockpitTouch()
				}
				m.renderInbox()
				if m.CockpitRegion() != ckRegionFocus {
					t.Fatal("missing focus region")
				}
			}
			if mode != "kept-detail" {
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b, c}})
			}
			if mode == "old-click" {
				if cmd, ok := m.CockpitClick(button.x0, button.y0); !ok || cmd != nil {
					t.Fatal("unexpected click")
				}
			}
			m.cockpitTouch()
			frame, _, _ := m.renderInbox()
			if mode != "kept-detail" && !strings.Contains(ansi.Strip(frame), "Choose a row.") {
				t.Fatal("missing prompt")
			}
			if mode != "kept-detail" && !strings.Contains(ansi.Strip(frame), "Birch") {
				t.Error("the list is hidden")
			}
			for _, want := range []string{"Birch", "Cedar"} {
				if mode == "kept-detail" {
					want = "Ash"
				}
				region := m.CockpitRegion()
				if cmd, ok := m.CockpitKey(config.ActionInboxDown); !ok || cmd != nil {
					t.Fatal("unexpected action")
				}
				m.CockpitSync()
				it, _ := m.inboxSelected()
				t.Logf("before=%s Down=%q want=%q", ckRegionNames[region], it.ID, want)
				if it.ID != want {
					t.Error("Down did not reach the expected row")
				}
			}
		})
	}
}
