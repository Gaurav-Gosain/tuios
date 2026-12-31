package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFolderNoticeOrder(t *testing.T) {
	for _, state := range []string{"partial", "failed", "complete", "unchanged", "cancelled"} {
		for _, order := range []string{"reply-event", "event-reply", "reply-snapshot", "snapshot-reply", "early-reply", "reply-early", "event-snapshot-reply", "snapshot-event-reply", "reply-snapshot-event"} {
			t.Run(state+"/"+order, func(t *testing.T) {
				m := newNarrowOS(t, 80, 24)
				j := m.filesNewJob("source", "/src", []string{"docs"}, "build", "/dst", false)
				r := session.TransferRow{ID: "1", Name: "docs", Kind: "dir", State: "done", Files: 2, FilesDone: 2, Verified: true, Dst: session.Endpoint{Host: "build"}}
				kind := "success"
				switch state {
				case "partial":
					r.FilesDone, r.ConflictsLeft, kind = 1, 1, "warning"
				case "failed":
					r.FilesDone, r.FailedFiles, r.Verified, r.State, r.Error, kind = 1, 1, false, "failed", "disk full", "error"
				case "unchanged":
					r.Same, kind = 2, "info"
				case "cancelled":
					r.State, r.FilesDone, r.Verified, kind = "cancelled", 0, false, ""
				}
				queued := session.TransferRow{ID: r.ID, Name: r.Name, State: "queued"}
				reply := filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: r.Name, Row: &queued}}
				event := transferEvent{Type: session.EventTransfer, Row: r}
				snapshot := transfersSnapshotMsg{Rows: []session.TransferRow{r}}
				for _, step := range strings.Split(order, "-") {
					switch step {
					case "reply":
						m.HandleFilesJobCall(reply)
					case "event":
						m.applyTransferEvents([]transferEvent{event})
					case "snapshot":
						m.applyTransfersSnapshot(snapshot)
					case "early":
						m.applyTransfersSnapshot(transfersSnapshotMsg{Rows: []session.TransferRow{queued}, Early: []transferEvent{event}})
					}
				}
				t.Logf("after %s: noticed=%v notices=%q", order, j.noticed, noticeTexts(m))
				assertNotice := func() {
					t.Helper()
					i := m.transferRowIndex(r.ID)
					if i < 0 || m.transfers.rows[i].State != r.State || !j.noticed {
						t.Fatalf("lost terminal result or unfinished job: index=%d noticed=%v", i, j.noticed)
					}
					if kind == "" {
						if len(m.Notifications) != 0 {
							t.Fatalf("cancelled notice %q", noticeTexts(m))
						}
						return
					}
					if len(m.Notifications) != 1 || m.Notifications[0].Type != kind {
						t.Fatalf("want one %s, got %q", kind, noticeTexts(m))
					}
					text := m.Notifications[0].Message
					if kind == "warning" && (!strings.Contains(text, "Check the destination.") || strings.Contains(text, "Checked.")) {
						t.Errorf("wrong partial notice %q", text)
					}
				}
				assertNotice()
				m.applyTransfersSnapshot(snapshot)
				m.HandleFilesJobCall(reply)
				m.applyTransferEvents([]transferEvent{event})
				assertNotice()
			})
		}
	}
}

func TestFolderHistoryQuiet(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	old := session.TransferRow{ID: "old", Name: "docs", Kind: "dir", State: "done", Files: 2, FilesDone: 1, ConflictsLeft: 1}
	snapshot := transfersSnapshotMsg{Rows: []session.TransferRow{old}}
	m.applyTransfersSnapshot(snapshot)
	j := m.filesNewJob("source", "/src", []string{"docs"}, "build", "/dst", false)
	m.applyTransfersSnapshot(snapshot)
	fresh := session.TransferRow{ID: "new", Name: "docs", State: "queued"}
	m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: fresh.Name, Row: &fresh}})
	m.applyTransfersSnapshot(snapshot)
	if j.noticed || len(m.Notifications) != 0 {
		t.Fatalf("old result became a new notice: %q", noticeTexts(m))
	}
}

func TestFolderSnapshotIdentity(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	one := m.filesNewJob("source", "/src", []string{"docs"}, "build", "/dst", false)
	two := m.filesNewJob("source", "/src", []string{"docs"}, "build", "/other", false)
	done := session.TransferRow{ID: "first", Name: "docs", Kind: "dir", State: "done", Files: 2, FilesDone: 2, Verified: true, Dst: session.Endpoint{Host: "build"}}
	partial := done
	partial.ID, partial.FilesDone, partial.ConflictsLeft = "second", 1, 1
	m.applyTransferRow(done, false)
	m.applyTransfersSnapshot(transfersSnapshotMsg{Rows: []session.TransferRow{done, partial}})
	if len(m.Notifications) != 1 || m.Notifications[0].Type != "success" {
		t.Fatal(noticeTexts(m))
	}
	for _, pair := range []struct {
		j  *filesJob
		id string
	}{{two, partial.ID}, {one, done.ID}} {
		r := session.TransferRow{ID: pair.id, Name: "docs", State: "queued"}
		m.HandleFilesJobCall(filesJobCallMsg{job: pair.j.id, call: transferCallMsg{Verb: "transfer-start", Name: r.Name, Row: &r}})
	}
	if !one.noticed || !two.noticed || len(m.Notifications) != 2 || m.Notifications[1].Type != "warning" || !strings.Contains(m.Notifications[1].Message, "Check the destination.") {
		t.Fatal(noticeTexts(m))
	}
}
