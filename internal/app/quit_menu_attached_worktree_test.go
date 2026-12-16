package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func quitMenuWorktreeOS(t *testing.T) *OS {
	t.Helper()
	m, _ := worktreeRailOS(t, 120, 40)
	m.SessionName = "repo-feat-one"
	m.SessionWorktree = &session.WorktreeInfo{}
	m.SessionWorktree.Repo, m.SessionWorktree.Branch, m.SessionWorktree.Path = "repo", "feat/one", "/w/repo-feat-one"
	return m
}

func quitMenuHasDelete(m *OS) bool {
	for _, it := range m.QuitMenuItems {
		if it.Kind == QuitDeleteWorktree {
			return true
		}
	}
	return false
}

// TestQuitMenuOffersTheWorktreeBeforeTheFirstListing covers a client that
// opens the quit menu after attaching, before its first full session listing
// arrives: the welcome seeds the listing with session names only, and the
// attached session's worktree record has come down with the session state.
// The menu is built once when it opens, so it must offer the delete row from
// that record.
func TestQuitMenuOffersTheWorktreeBeforeTheFirstListing(t *testing.T) {
	m := quitMenuWorktreeOS(t)
	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "plain"}, {Name: "repo-feat-one"}})

	m.OpenQuitMenu()

	if !quitMenuHasDelete(m) {
		t.Fatalf("quit menu rows %+v: no worktree delete for the attached worktree session", m.QuitMenuItems)
	}
}

// TestSessionMenuConfirmsWorktreeKillBeforeTheFirstListing covers the
// attached worktree session's row menu before the first full listing: its
// kill-and-quit row must raise the close confirmation, which takes the
// worktree into account, not kill the session at once. A plain session's
// row stays instant.
func TestSessionMenuConfirmsWorktreeKillBeforeTheFirstListing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		worktree bool
		want     string
	}{
		{"worktree session", true, "prefix_close_session"},
		{"plain session", false, "kill_session_quit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := quitMenuWorktreeOS(t)
			if !tc.worktree {
				m.SessionWorktree = nil
			}
			m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "plain"}, {Name: "repo-feat-one"}})

			_, items := m.sessionMenu("repo-feat-one")

			var got []string
			for _, it := range items {
				if it.Label == "Kill session and quit" {
					got = append(got, it.Action)
				}
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("kill-and-quit rows %v, want [%s]", got, tc.want)
			}
		})
	}
}

// TestQuitMenuListingRecordWinsOverTheAttachRecord covers the listing and
// the attach record both present: the menu reads the listing's copy, the one
// that carries the live lock flags. Here the listing names a main checkout,
// which has no delete row, and the attach record a linked worktree.
func TestQuitMenuListingRecordWinsOverTheAttachRecord(t *testing.T) {
	m := quitMenuWorktreeOS(t)
	listed := &session.WorktreeInfo{Main: true}
	listed.Repo, listed.Branch, listed.Path = "repo", "main", "/w/repo"
	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "plain"}, {Name: "repo-feat-one", Worktree: listed}})

	m.OpenQuitMenu()

	if quitMenuHasDelete(m) {
		t.Fatalf("quit menu rows %+v: a delete row, though the listing names a main checkout", m.QuitMenuItems)
	}
}

// TestSessionWorktreeAttachRecordIsOnlyTheAttachedSessions covers another
// session with no listing record: the attached session's record must not
// answer for it.
func TestSessionWorktreeAttachRecordIsOnlyTheAttachedSessions(t *testing.T) {
	m := quitMenuWorktreeOS(t)
	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{{Name: "plain"}, {Name: "repo-feat-one"}})

	if info := m.sessionWorktreeInfo("plain"); info != nil {
		t.Fatalf("sessionWorktreeInfo(plain) = %+v, want nil", info)
	}
}
