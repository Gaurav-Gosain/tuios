package session

import (
	"os"
	"slices"
	"testing"
)

// TestALockedFileGivesNoAccess: tuios was killed after it locked the old file
// and before it saved the new one, or the file could not be written at all.
func TestALockedFileGivesNoAccess(t *testing.T) {
	for _, perm := range []os.FileMode{0, 0o400, 0o600} {
		defer useResurrectionDir(t.TempDir())()
		if err := SaveSessionForResurrection(&SessionState{Name: "crew", Windows: []WindowState{
			{ID: "a", Title: "kept", Grants: []string{"admin"}, LeadAnswers: []string{"tools"}}, {ID: "b"},
		}}); err != nil {
			t.Fatal(err)
		}
		path, _ := getResurrectionPath("crew")
		if perm == 0 && !lockSaved(path) || os.Chmod(path, perm) != nil {
			t.Fatal("the file was not locked")
		}
		for range 2 {
			st, dropped, err := loadResurrectionState("crew", true)
			if err != nil || len(st.Windows) != 2 || st.Windows[0].Title != "kept" {
				t.Fatalf("mode %o: the layout is lost: %v", perm, err)
			}
			if perm == 0o600 {
				if dropped || !slices.Equal(st.Windows[0].Grants, []string{"admin"}) || st.Windows[1].Grants != nil {
					t.Errorf("a good file lost its access: %+v", st.Windows)
				}
				continue
			}
			for _, w := range st.Windows {
				if g := savedGrants(w.Grants); !dropped || g == nil || *g != 0 || w.LeadAnswers != nil {
					t.Errorf("mode %o: pane %s holds %v and %v", perm, w.ID, w.Grants, w.LeadAnswers)
				}
			}
		}
		if err := SaveSessionForResurrection(&SessionState{Name: "crew", Windows: []WindowState{{ID: "a", Grants: []string{"read"}}}}); err != nil {
			t.Fatal(err)
		}
		if _, dropped, err := loadResurrectionState("crew", true); err != nil || dropped {
			t.Errorf("mode %o: the next save did not unlock the file: %v", perm, err)
		}
	}
}

// TestAnOlderCopyDoesNotReplaceALockedFile: the periodic save took its copy
// before the access was taken away, the save of the removal failed, and the
// periodic save works.
func TestAnOlderCopyDoesNotReplaceALockedFile(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	f.sess.saveLeadAnswers(pane, leadTools)
	if !f.sess.persistNow() {
		t.Fatal("seed")
	}
	old := f.sess.ResurrectionState()
	f.sess.saveLeadAnswers(pane, 0)
	dir := getResurrectionDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	saved, locked := f.sess.persistTaken(func(bool) {})
	_ = os.Chmod(dir, 0o700)
	if saved || !locked {
		t.Skipf("the folder still takes writes: saved %v, locked %v", saved, locked)
	}
	if err := f.sess.persist(old); err != nil {
		t.Fatal(err)
	}
	st, err := LoadResurrectionState("crew")
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := findWindowState(st, pane); len(w.LeadAnswers) != 0 {
		t.Errorf("the older copy brought back %v", w.LeadAnswers)
	}
}
