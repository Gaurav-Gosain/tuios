package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestReturnInboxDismiss(t *testing.T) {
	a := item("a", session.AttentionNotice, "here", "w1", "Ready", 1)
	b := item("b", session.AttentionNotice, "here", "w2", "Ready", 2)
	for _, tc := range []string{"event first", "reply first", "refused"} {
		t.Run(tc, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 80, 22
			m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				if verb != "dismiss-attention" || p["id"] != a.ID {
					t.Fatalf("dismissed %s %v", verb, p)
				}
				if tc == "refused" {
					return nil, errors.New("refused")
				}
				return nil, nil
			}, func() string { return "nonce" })
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
			m.OpenInboxOn(a.ID)
			m.renderInbox()
			cmd := m.InboxDismiss()
			if cmd == nil {
				t.Fatal("no dismiss")
			}
			if tc != "event first" {
				m.applyInboxDismissed(cmd().(InboxDismissedMsg))
			}
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b}})
			m.CockpitSync()
			if tc == "event first" {
				m.applyInboxDismissed(cmd().(InboxDismissedMsg))
			}
			got, _ := m.inboxSelected()
			want := b.ID
			if tc == "refused" {
				want = ""
			}
			if got.ID != want || len(m.Inbox.ck.closing) != 0 {
				t.Fatalf("got %q, want %q, closing %v", got.ID, want, m.Inbox.ck.closing)
			}
		})
	}
}

func TestReturnInboxLocalResume(t *testing.T) {
	offer := func(id string) session.AttentionItem {
		it := item(id, session.AttentionResume, "here", id, "", 1)
		it.Batch, it.Ended = "work", "finished"
		return it
	}
	a, b, c, d := offer("a"), offer("b"), offer("c"), offer("d")
	for _, tc := range []struct {
		name string
		next []session.AttentionItem
		want string
	}{
		{"one resumed", []session.AttentionItem{a, c}, "b:work"},
		{"last offer", []session.AttentionItem{a}, "i:a"},
		{"substitution", []session.AttentionItem{a, d}, ""},
		{"addition", []session.AttentionItem{a, c, d}, ""},
		{"failed", []session.AttentionItem{a, c}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = 80, 22
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b, c}})
			m.OpenInbox("")
			if !m.cockpitSelectKey("b:work") {
				t.Fatal("missing group")
			}
			m.expectInboxClose(b.ID)
			if tc.name == "last offer" {
				m.expectInboxClose(c.ID)
			}
			if tc.name == "failed" {
				m.applyInboxResumed(InboxResumedMsg{ID: b.ID, Err: errors.New("refused")})
			}
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: tc.next})
			m.CockpitSync()
			if key := m.Inbox.ck.key; key != tc.want {
				t.Errorf("selected %q, want %q", key, tc.want)
			}
		})
	}
}
