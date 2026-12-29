package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestFilesFolderOmission(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  session.TransferRow
	}{
		{"denied", session.TransferRow{Denied: 1}},
		{"link", session.TransferRow{Skipped: 1}},
		{"conflict", session.TransferRow{ConflictsLeft: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newNarrowOS(t, 60, 20)
			j := m.filesNewJob("source", "/work", []string{"a", "b"}, "dest", "/in", false)
			for _, name := range j.names {
				r := session.TransferRow{ID: name, Name: name, State: "done", FilesDone: 1, Verified: true}
				if name == "b" {
					r.Kind = "dir"
					r.Denied = tc.row.Denied
					r.Skipped = tc.row.Skipped
					r.ConflictsLeft = tc.row.ConflictsLeft
				}
				m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: name, Row: &r}})
			}
			if len(m.Notifications) != 1 || m.Notifications[0].Type == "success" || strings.Contains(strings.Join(noticeTexts(m), " "), "Checked") {
				t.Errorf("incomplete folder notice %q", noticeTexts(m))
			}
			pal := theme.UIPtr()
			c := new(ckCanvas).reset(60, 4, pal.Panel)
			m.drawFilesCopies(c, pal, 0, 60, 4, 0)
			lines := strings.Split(ansi.Strip(c.render()), "\n")
			for _, i := range []int{0, 1, 3} {
				if !strings.Contains(lines[i], "partial") {
					t.Errorf("row %d hides omission: %q", i, lines[i])
				}
			}
			if !strings.Contains(lines[2], "matches") {
				t.Errorf("complete child lost its check: %q", lines[2])
			}
		})
	}
}
