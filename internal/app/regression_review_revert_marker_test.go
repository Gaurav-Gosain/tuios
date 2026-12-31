package app

import "testing"

func TestReviewRevertMarkerBelongsToOneAttempt(t *testing.T) {
	step := &reviewRevertStep{path: "a.go", line: 7, lines: 2}
	r := reviewState{undo: []reviewUndoStep{{session: "s", window: "one", revert: step}}}
	r.diff = &reviewDiffResult{Session: "s", Window: "one"}
	if r.reviewLastRevert(step.path) != step {
		t.Fatal("The original diff lost the revert marker.")
	}
	r.diff = &reviewDiffResult{Session: "other", Window: "one"}
	if r.reviewLastRevert(step.path) != nil {
		t.Fatal("Another attempt shows the revert marker.")
	}
	r.diff = &reviewDiffResult{Session: "s", Window: "two"}
	if r.reviewLastRevert(step.path) != nil {
		t.Fatal("Another pane shows the revert marker.")
	}
}
