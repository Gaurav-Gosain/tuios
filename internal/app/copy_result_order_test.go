package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCopyResultOrder(t *testing.T) {
	for _, tc := range []struct {
		name     string
		old, new string
		before   int64
		after    int64
	}{
		{"retry-at-end", "failed", "done", 100, 100},
		{"retry-fewer-bytes", "failed", "done", 100, 60},
		{"retry-more-bytes", "failed", "done", 40, 100},
		{"retry-cancelled", "failed", "cancelled", 40, 0},
		{"retry-failed", "failed", "failed", 80, 20},
		{"checked-then-unchecked", "done", "done", 100, 100},
		{"unchecked-then-checked", "done", "done", 60, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := session.TransferRow{ID: "one", Name: "report", State: tc.old, Ended: 1000, Done: tc.before, Verified: tc.old == "done" && tc.name != "unchecked-then-checked"}
			next := session.TransferRow{ID: old.ID, Name: old.Name, State: tc.new, Ended: 2000, Done: tc.after, Verified: tc.new == "done" && tc.name != "checked-then-unchecked"}
			for _, reverse := range []bool{false, true} {
				list, event := next, old
				if reverse {
					list, event = event, list
				}
				m := new(OS)
				m.applyTransfersSnapshot(transfersSnapshotMsg{Rows: []session.TransferRow{list}, Early: []transferEvent{{Type: session.EventTransfer, Row: event}}})
				if len(m.transfers.rows) != 1 {
					t.Fatalf("got %d rows", len(m.transfers.rows))
				}
				r := m.transfers.rows[0]
				if r.Ended != next.Ended || r.State != next.State || r.Verified != next.Verified {
					t.Errorf("event ended at %d, list at %d, got %s at %d, checked %t", event.Ended, list.Ended, r.State, r.Ended, r.Verified)
				}
			}
		})
	}
}
