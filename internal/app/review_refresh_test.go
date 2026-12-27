package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func pagedReviewDiff(path string, rows int) *reviewDiffResult {
	return &reviewDiffResult{Files: []review.File{{
		Path: path, Paged: true, Hunks: []review.Hunk{{Header: "@@ changes @@", Rows: rows}},
	}}}
}

func TestReviewPagesAfterFileDisappears(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("first", 5000)})
	m.ReviewEdge(true)
	if m.review.cursor < 4000 {
		t.Fatal("the cursor did not reach the end of the first file")
	}
	m.applyReviewDiff(ReviewDiffMsg{Live: true, Diff: pagedReviewDiff("second", 500)})
	if m.reviewPageRead() == nil || m.review.pages[reviewPageKey{path: "second"}] != reviewPageAsked {
		t.Fatal("the review did not request the first page of the remaining file")
	}
}

func TestReviewIgnoresPageFromPreviousDiff(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(`{"page":{"lines":[{"op":"add","text":"previous"}]}}`), nil
	}
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("same", 500)})
	cmd := m.reviewPageRead()
	if cmd == nil {
		t.Fatal("the review did not request a page")
	}
	m.applyReviewDiff(ReviewDiffMsg{Live: true, Diff: pagedReviewDiff("same", 500)})
	m.applyReviewPage(cmd().(ReviewPageMsg))
	next := m.reviewPageRead()
	if next == nil {
		t.Fatal("the old page stopped the review from requesting the new page")
	}
	if line := m.review.diff.Files[0].Hunks[0].Lines[0]; line.Text != "" {
		t.Fatalf("the old page replaced a line in the new diff with %q", line.Text)
	}
	current := next().(ReviewPageMsg)
	current.Lines[0].Text = "current"
	m.applyReviewPage(current)
	m.applyReviewPage(cmd().(ReviewPageMsg))
	if line := m.review.diff.Files[0].Hunks[0].Lines[0]; line.Text != "current" {
		t.Fatalf("the review kept %q instead of the current page", line.Text)
	}
}

func TestReviewPagesAfterManualReload(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	m.review.pending = true
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("same", 5000)})
	m.ReviewEdge(true)
	m.applyReviewDiff(ReviewDiffMsg{Diff: pagedReviewDiff("same", 500)})
	if m.reviewPageRead() == nil || m.review.pages[reviewPageKey{path: "same", page: 1}] != reviewPageAsked {
		t.Fatal("the review did not request the last remaining page")
	}
}

func TestReviewLateRefreshKeepsSavedNote(t *testing.T) {
	m, f := reviewOS(t)
	openReviewed(t, m)
	late := m.reviewLiveStart()()
	m.ReviewMove(1)
	m.ReviewNote(false)
	m.ReviewEditorType("say where it runs")
	runMsg(t, m, m.ReviewEditorSubmit())
	m.Update(late)
	if len(f.notes) != 1 || len(m.review.notes) != 1 || rowWith(reviewFrameText(t, m), "note: say where it runs") < 0 {
		t.Fatalf("after the old refresh, daemon notes %v, review notes %v", f.notes, m.review.notes)
	}
	f.notes[0].Text = "updated on the daemon"
	runMsg(t, m, m.ReviewReload())
	if len(m.review.notes) != 1 || m.review.notes[0].Text != f.notes[0].Text {
		t.Fatal("the next refresh did not update the note")
	}
}

func TestReviewFailedSaveKeepsDraft(t *testing.T) {
	m, f := reviewOS(t)
	openReviewed(t, m)
	m.ReviewMove(1)
	m.ReviewNote(false)
	m.ReviewEditorType("say where it runs")
	m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return nil, errors.New("connection lost")
	}, func() string { return "nonce-1" })
	runMsg(t, m, m.ReviewEditorSubmit())
	lines := reviewFrameText(t, m)
	if !m.ReviewEditing() || rowWith(lines, "say where it runs") < 0 || rowWith(lines, "connection lost") < 0 {
		t.Fatalf("the failed save did not show the draft and the error: %v", lines)
	}
	m.SetInboxVerbCaller(f.call, func() string { return "nonce-1" })
	runMsg(t, m, m.ReviewEditorSubmit())
	if m.ReviewEditing() || len(f.notes) != 1 || f.notes[0].Text != "say where it runs" || f.notes[0].Line != 40 {
		t.Fatalf("retry left the editor open or changed the note: %v", f.notes)
	}
}

func TestReviewAttachedHostDoesNotWatchLocalFiles(t *testing.T) {
	m, f := reviewOS(t)
	m.AttachedHost = "alpha"
	f.diff["worktree"] = t.TempDir()
	openReviewed(t, m)
	if dirs, _, _ := m.reviewLiveTargets(); len(dirs) != 0 {
		t.Fatalf("watching this machine for changes on alpha: %v", dirs)
	}
}

func TestReviewReloadDuringNote(t *testing.T) {
	m, _ := reviewOS(t)
	openReviewed(t, m)
	reload := m.ReviewReload()
	m.ReviewMove(1)
	m.ReviewNote(false)
	m.ReviewEditorType("keep this")
	runMsg(t, m, reload)
	if !m.ReviewEditing() || rowWith(reviewFrameText(t, m), "keep this") < 0 {
		t.Fatal("the reload discarded the draft")
	}
	save := m.ReviewEditorSubmit()
	if !m.ReviewEditing() || m.ReviewEditorSubmit() != nil {
		t.Fatal("the pending save closed the editor or accepted a duplicate")
	}
	runMsg(t, m, save)
	if m.ReviewEditing() || len(m.review.notes) != 1 {
		t.Fatal("the save did not finish")
	}
}
