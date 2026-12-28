package session

import (
	"os/exec"
	"testing"
	"time"
)

// TestAnAgentInANewPaneHasTheRightsOfItsOldPane: a resume opens a new pane when
// text stands at the prompt. The agent there may do what it could do in the old
// pane, and stays under the pane that started it.
func TestAnAgentInANewPaneHasTheRightsOfItsOldPane(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct {
		name  string
		given *Grants
		by    string
	}{
		{"the default", nil, ""},
		{"given by the person", new(GrantRead | GrantRespond), grantsByPerson},
		{"given at the start", new(GrantRead), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEndedCrew(t)
			lead := e.sess.GetState().Windows[0].ID
			id, pty := e.shell("ui", bash, true)
			changePane := func(change func(*WindowState)) {
				t.Helper()
				if err := e.sess.mutateState(func(st *SessionState) error {
					i, err := findWindowStateIndex(st.Windows, id)
					if err == nil {
						change(&st.Windows[i])
					}
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			changePane(func(w *WindowState) {
				w.OpenedBy, w.Grants, w.GrantsBy = lead, grantNamesPtr(tc.given), tc.by
			})
			e.d.manager.grants.set(id, tc.given)
			e.d.settle()
			was, explicit := e.d.manager.grants.effective(id)
			e.write(pty, "echo ran; ")
			waitPaneHolds(t, e.c, "crew", id, "echo ran;")
			eventually(t, "the row says that a new pane opens", 5*time.Second, func() bool { it, _ := e.offer(id); return it.NewPane })
			fresh, _ := e.resume(id)["window_id"].(string)
			if fresh == id || fresh == "" {
				t.Fatal("the agent did not get a new pane")
			}
			if now, set := e.d.manager.grants.effective(fresh); now != was || set != explicit {
				t.Errorf("the new pane holds %v (given %v), and the old one held %v (given %v)", now, set, was, explicit)
			}
			w, _ := findWindowState(e.sess.GetState(), fresh)
			if w.OpenedBy != lead || w.GrantsBy != tc.by {
				t.Errorf("the new pane is opened by %q with grants by %q, want %q and %q", w.OpenedBy, w.GrantsBy, lead, tc.by)
			}
			if tc.by == grantsByPerson {
				return
			}
			e.d.manager.grants.set(lead, new(Grants))
			e.d.settle()
			if now, _ := e.d.manager.grants.effective(fresh); now&^GrantUI != 0 {
				t.Errorf("the pane that started the agent lost its rights, and the agent still holds %v", now)
			}
		})
	}
}
