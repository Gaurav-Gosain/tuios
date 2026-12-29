package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesSingleFolderNotice(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  session.TransferRow
	}{
		{"denied", session.TransferRow{Denied: 1}},
		{"skipped", session.TransferRow{Skipped: 1}},
		{"conflict", session.TransferRow{ConflictsLeft: 1}},
		{"skipped conflict", session.TransferRow{ConflictsSkipped: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newNarrowOS(t, 60, 20)
			r := tc.row
			r.Name, r.ID, r.Dst.Host = "notes", "1", "dest"
			r.Kind, r.State, r.Files, r.FilesDone, r.Verified = "dir", "done", 2, 1, true
			m.applyTransferRow(r, false)
			if len(m.Notifications) != 1 || m.Notifications[0].Type != "warning" ||
				strings.Contains(m.Notifications[0].Message, "Checked.") || !strings.Contains(m.Notifications[0].Message, "Check the destination.") {
				t.Errorf("incomplete folder notice %q", noticeTexts(m))
			}
		})
	}
}
