package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

// TestReviewAsksAgainForPendingAuthors: a diff whose authors are still being
// read shows at once, and one later read brings them. A diff that has them
// makes no other read.
func TestReviewAsksAgainForPendingAuthors(t *testing.T) {
	m, f := reviewOS(t)
	f.diff["authors_pending"] = true
	openReviewed(t, m)
	if m.reviewAuthorsLater() == nil && !m.review.live.asking {
		t.Fatal("pending authors plan no later read")
	}
	if m.reviewAuthorsLater() != nil {
		t.Fatal("a second read was planned beside the first")
	}
	delete(f.diff, "authors_pending")
	f.diff["authors"] = []review.Author{{Kind: "person"}}
	m.review.live.lastEnd = m.review.live.lastEnd.Add(-reviewAuthorsAgain)
	cmd := m.applyReviewLiveChanged(ReviewLiveChangedMsg{Gen: m.review.gen, Held: true})
	if cmd == nil || m.review.live.asking {
		t.Fatal("the planned moment made no read")
	}
	runMsg(t, m, cmd)
	if len(m.review.diff.Authors) != 1 {
		t.Fatalf("the later read shows %d authors, want 1", len(m.review.diff.Authors))
	}
	if m.reviewAuthorsLater() != nil {
		t.Fatal("a diff with its authors plans another read")
	}
}

// TestFilesGitAsksAgainForPendingAuthors: the file view does the same.
func TestFilesGitAsksAgainForPendingAuthors(t *testing.T) {
	m := shotOS(t)
	m.filesGit.gen = 7
	m.filesGit.repos = map[string]*filesGitRepo{"/r": {root: "/r", reading: true}}
	r := m.filesGit.repos["/r"]
	m.applyFilesGit(filesGitMsg{gen: 7, root: "/r", diff: &reviewDiffResult{}})
	if r.reading {
		t.Fatal("a diff with its authors plans another read")
	}
	m.applyFilesGit(filesGitMsg{gen: 7, root: "/r", diff: &reviewDiffResult{AuthorsPending: true}})
	if !r.reading || r.diff == nil {
		t.Fatal("pending authors plan no later read, or the marks did not show")
	}
	if m.applyFilesGitGo(filesGitGoMsg{gen: 7, root: "/r"}) == nil || !r.reading {
		t.Fatal("the planned moment made no read")
	}
}
