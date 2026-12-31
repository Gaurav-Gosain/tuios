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

func TestPartialFolderCounts(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  session.TransferRow
		want string
	}{
		{"new and skipped item", session.TransferRow{Files: 2, FilesDone: 2, Skipped: 1}, "Copied 2 files of docs to build. TUIOS skipped 1 item. Check the destination."},
		{"unchanged and failed", session.TransferRow{Files: 2, FilesDone: 1, Same: 1, FailedFiles: 1}, "TUIOS did not copy all items from docs to build. Skipped 1 file that is already there. 1 file did not copy. Check the destination."},
		{"new and failed", session.TransferRow{Files: 3, FilesDone: 2, FailedFiles: 1}, "Copied 2 files of docs to build. 1 file did not copy. Check the destination."},
		{"conflict and skipped item", session.TransferRow{Files: 1, ConflictsLeft: 1, Skipped: 1}, "TUIOS did not copy all items from docs to build. TUIOS skipped 1 item. Skipped 1 file that is already there. Check the destination."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newNarrowOS(t, 80, 24)
			r := tc.row
			r.ID, r.Kind, r.State, r.Name, r.Dst.Host, r.Verified = "1", "dir", "done", "docs", "build", true
			m.applyTransferRow(r, false)
			if len(m.Notifications) != 1 || m.Notifications[0].Type != "warning" || m.Notifications[0].Message != tc.want {
				t.Errorf("got %q, want one warning %q", noticeTexts(m), tc.want)
			}
		})
	}
}

func TestFailedFolderNotice(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	r := session.TransferRow{ID: "1", Name: "docs", Kind: "dir", State: "failed", Error: "disk full", Files: 4, FilesDone: 2, Same: 1, ConflictsSkipped: 1, FailedFiles: 1, Skipped: 2}
	r.Dst.Host = "build"
	m.applyTransferRow(r, false)
	if len(m.Notifications) != 1 || m.Notifications[0].Type != "error" {
		t.Fatalf("want one error, got %q", noticeTexts(m))
	}
	text := m.Notifications[0].Message
	want := "The copy of docs to build stopped: disk full. Copied 1 file. TUIOS skipped 2 items. Skipped 2 files that are already there. 1 item failed. Check the destination."
	if !strings.HasPrefix(text, want) || !strings.Contains(text, "try again.") || strings.Contains(text, "Checked.") {
		t.Errorf("incomplete failure notice %q", text)
	}
}

func TestFilesOneFolderCounts(t *testing.T) {
	for _, state := range []string{"done", "failed"} {
		t.Run(state, func(t *testing.T) {
			m := newNarrowOS(t, 80, 24)
			j := m.filesNewJob("source", "/work", []string{"docs"}, "build", "/dst", false)
			r := session.TransferRow{ID: "1", Name: "docs", State: state, Kind: "dir", Files: 4, FilesDone: 3, Same: 1, ConflictsLeft: 1}
			r.Dst.Host = "build"
			if state == "failed" {
				r.Files, r.FailedFiles, r.Error = 5, 1, "disk full"
			}
			m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: r.Name, Row: &r}})
			m.applyTransferRow(r, true)
			if len(m.Notifications) != 1 {
				t.Fatalf("want one notice, got %q", noticeTexts(m))
			}
			text := m.Notifications[0].Message
			for _, want := range []string{"Copied 2 files", "Skipped 2 files", "Check the destination."} {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in %q", want, text)
				}
			}
		})
	}
}

func TestFilesFolderWithAnotherFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  session.TransferRow
		want string
	}{
		{"clean", session.TransferRow{State: "done", Files: 2, FilesDone: 2, Verified: true}, "Copied 2 items to build. Checked."},
		{"conflict", session.TransferRow{State: "done", Files: 1, ConflictsLeft: 1}, "Copied 1 item to build. Skipped 1 file that is already there. Check the destination."},
		{"failed", session.TransferRow{State: "failed", Files: 2, FilesDone: 1, FailedFiles: 1, Error: "disk full"}, "Copied 1 of 2 items to build. The copy of docs to build stopped: disk full. Check the destination."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newNarrowOS(t, 80, 24)
			j := m.filesNewJob("source", "/work", []string{"docs", "notes.md"}, "build", "/dst", false)
			folder := tc.row
			folder.ID, folder.Kind, folder.Name = "1", "dir", "docs"
			file := session.TransferRow{ID: "2", Kind: "file", Name: "notes.md", Files: 1, FilesDone: 1, State: "done", Verified: true}
			for _, r := range []session.TransferRow{folder, file} {
				r.Dst.Host = "build"
				m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: r.Name, Row: &r}})
			}
			if len(m.Notifications) != 1 {
				t.Fatalf("want one notice, got %q", noticeTexts(m))
			}
			n := m.Notifications[0]
			if !strings.Contains(n.Message, tc.want) || tc.name != "clean" && (n.Type != "warning" || strings.Contains(n.Message, "Checked.")) {
				t.Errorf("got %s %q, want %q", n.Type, n.Message, tc.want)
			}
		})
	}
}
