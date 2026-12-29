package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesLateStartReply(t *testing.T) {
	for _, state := range []string{"done", "cancelled", "failed"} {
		t.Run(state, func(t *testing.T) {
			m := newNarrowOS(t, 60, 20)
			j := m.filesNewJob("source", "/work", []string{"a"}, "dest", "/in", false)
			r := session.TransferRow{ID: "1", Name: "a", Dst: session.Endpoint{Host: "dest"}, State: state, FilesDone: 1, Verified: true}
			m.applyTransferRow(r, false)
			count := len(m.Notifications)
			old := session.TransferRow{ID: r.ID, Name: r.Name, State: "queued"}
			m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: r.Name, Row: &old}})
			if got := m.transfers.rows[0].State; got != state || !j.noticed || len(m.Notifications) != count {
				t.Errorf("late reply changed %s to %s, noticed %v, notices %q", state, got, j.noticed, noticeTexts(m))
			}
			if state == "failed" {
				m.applyTransferCall(transferCallMsg{Verb: "transfer-resume", Row: &old})
				if m.transfers.rows[0].State != "queued" {
					t.Error("retry did not start")
				}
			}
		})
	}
}
