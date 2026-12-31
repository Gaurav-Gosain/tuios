package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestQuickLookLeavesChangesWhenTheFileIsClean(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	target := quickLookTarget{name: "story.txt", path: "/repo/story.txt"}
	q := &m.quickLook
	m.explorer.open, m.explorer.look = true, true
	q.open, q.files = true, true
	repo := &filesGitRepo{root: "/repo"}
	m.filesGit.repos = map[string]*filesGitRepo{repo.root: repo}
	diff := &reviewDiffResult{Files: []review.File{{Path: target.name, Status: "M"}}}
	m.applyFilesGit(filesGitMsg{root: repo.root, diff: diff})
	m.quickLookShow(target)
	m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: target, kind: "text", lines: []string{"old"}}})
	m.applyFilesGit(filesGitMsg{root: repo.root, diff: diff})
	if q.view != quickLookViewChanges || q.fetching {
		t.Fatal("A refresh hid changes that still exist.")
	}
	m.applyFilesGit(filesGitMsg{root: repo.root, diff: &reviewDiffResult{}})
	if q.quickLookOffMain() || q.res != nil || !q.fetching || q.target != target {
		t.Fatal("Quick Look did not request the file after its last change disappeared.")
	}
	m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: target, kind: "text", lines: []string{"restored"}}})
	if q.res.lines[0] != "restored" || q.quickLookOffMain() {
		t.Fatal("Quick Look did not show the restored file.")
	}
}
