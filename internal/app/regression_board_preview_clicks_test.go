package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardPreviewClicksReachOnlyVisibleRows(t *testing.T) {
	for _, tc := range []struct {
		width      int
		zoom, side bool
	}{{110, false, false}, {180, true, false}, {200, false, true}} {
		m := inboxOS(t, zeroSettle())
		m.ShowInbox = true
		ck := &m.Inbox.ck
		ck.board = true
		row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, Title: "First", AttachmentCount: 2}
		m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
		if !m.cockpitSelectKey("t:here/t1") {
			t.Fatal("Cannot select the card.")
		}
		m.Width = tc.width
		m.UserConfig.Agents.CardPreview = config.CardPreviewAuto
		ck.kb.pv.open, ck.kb.pv.zoom = true, tc.zoom
		ck.card = &ckTaskDetail{key: ckTaskKey(row), attachments: []session.TaskAttachment{
			{Name: "One", Kind: session.AttachLink, URL: "https://example.org/one"},
			{Name: "Two", Kind: session.AttachLink, URL: "https://example.org/two"},
		}}
		m.renderCockpit()
		var cardHit bool
		var action ckHit
		for _, h := range ck.hits {
			if h.kind == ckHitRow && h.key == "t:here/t1" {
				cardHit = true
			}
			if h.action == "pv-att:1" {
				action = h
			}
		}
		x := 20
		if tc.side {
			x = action.x0 + 20
		}
		if action.action == "" || x < action.x0 || x >= action.x1 {
			t.Fatalf("Expected the second attachment at column %d for width %d.", x, tc.width)
		}
		m.CockpitClick(x, action.y0)
		if ck.kb.pv.att != 1 || ck.kb.drag != nil {
			t.Fatalf("The click missed the second attachment at width %d.", tc.width)
		}
		if cardHit != tc.side {
			t.Fatalf("The card target does not match the visible layout at width %d.", tc.width)
		}
	}
}
