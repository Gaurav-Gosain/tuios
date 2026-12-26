package session

import "testing"

func TestRexLabelUsesStoredTitle(t *testing.T) {
	sess := newTestSession(t)
	sess.stateMu.Lock()
	sess.state.Windows = []WindowState{{ID: "one", PTYID: "pty", Title: "saved"}}
	sess.stateMu.Unlock()
	live := "live"
	p := &PTY{ID: "pty"}
	p.title.Store(&live)
	sess.ptysMu.Lock()
	sess.ptys[p.ID] = p
	sess.ptysMu.Unlock()
	defer func() {
		sess.ptysMu.Lock()
		delete(sess.ptys, p.ID)
		sess.ptysMu.Unlock()
	}()
	key := rexPaneKey{sess: sess, window: "one"}
	w, ok := key.state()
	if !ok {
		t.Fatal("The window is missing.")
	}
	if got := rexBlockLabel(w, false); got != "saved" {
		t.Errorf("Rex label = %q, want saved", got)
	}
	w.Title = "changed"
	again, ok := key.state()
	if !ok || again.Title != "saved" {
		t.Error("A label change reached the stored window.")
	}
}
