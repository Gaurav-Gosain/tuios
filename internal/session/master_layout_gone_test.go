package session

import "testing"

// TestGoneWorkspaceForgetsItsMasterLayout closes the last panes of a
// workspace whose masters were put on top. The workspace is gone, so the
// session closes the gap and the gone number moves to the end. Its master
// layout went with it, and new workspace later reached that number and put
// the masters on top whatever the configured position was. Workspace 1 keeps
// its panes and its layout.
func TestGoneWorkspaceForgetsItsMasterLayout(t *testing.T) {
	setup := func(t *testing.T) *Session {
		sess := newTestSession(t)
		sess.UpdateState(&SessionState{
			CurrentWorkspace: 1,
			Windows: []WindowState{
				{ID: "w1", Workspace: 1},
				{ID: "w2a", Workspace: 2},
				{ID: "w2b", Workspace: 2},
			},
		})
		for _, ws := range []int{1, 2} {
			if _, err := sess.ApplyMasterLayout(&MasterLayoutPayload{Workspace: ws, Layout: MasterLayoutState{Position: "top", Count: 1}}); err != nil {
				t.Fatalf("set the master layout of workspace %d: %v", ws, err)
			}
		}
		return sess
	}
	check := func(t *testing.T, sess *Session) {
		t.Helper()
		got := sess.GetState().WorkspaceMasterLayout
		if len(got) != 1 || got[1].Position != "top" {
			t.Errorf("master layouts are %v, want only workspace 1 on top", got)
		}
	}
	t.Run("closed by the daemon", func(t *testing.T) {
		sess := setup(t)
		for _, id := range []string{"w2a", "w2b"} {
			if _, err := sess.CloseDaemonWindow(id, ""); err != nil {
				t.Fatalf("close %s: %v", id, err)
			}
		}
		check(t, sess)
	})
	t.Run("closed by a client push", func(t *testing.T) {
		sess := setup(t)
		st := sess.GetState()
		st.Windows = []WindowState{{ID: "w1", Workspace: 1}}
		sess.UpdateState(st)
		check(t, sess)
	})
}
