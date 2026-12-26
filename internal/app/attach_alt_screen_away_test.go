package app

import "testing"

// TestAttachKnowsTheScreenOfAProgramThatChangedItWhileAway holds the alternate
// screen flag of a window to the one of its emulator after an attach, for one
// pane and for many, because the wheel and the scroll keys read the flag.
func TestAttachKnowsTheScreenOfAProgramThatChangedItWhileAway(t *testing.T) {
	for _, panes := range []int{1, 3} {
		r := newRig(t, panes)
		pty := r.win(0).PTYID
		r.detach()
		r.feedPTY(pty, "printf '\\033[?1049h\\033[H\\033[2JAL''T-AWAY\\r\\n'", "ALT-AWAY")
		r.attach()
		w := r.winByPTY(pty)
		if !w.Terminal.IsAltScreen() || !w.IsAltScreen() || !w.ContentDirty {
			t.Errorf("%d panes, entered while away: emulator %v, window %v, dirty %v, want all true", panes, w.Terminal.IsAltScreen(), w.IsAltScreen(), w.ContentDirty)
		}
		r.m.SyncStateToDaemon()
		r.settle()
		r.detach()
		r.feedPTY(pty, "printf '\\033[?1049lMA''IN-AWAY\\r\\n'", "MAIN-AWAY")
		r.attach()
		w = r.winByPTY(pty)
		if w.Terminal.IsAltScreen() || w.IsAltScreen() {
			t.Errorf("%d panes, left while away: emulator %v, window %v, want both false", panes, w.Terminal.IsAltScreen(), w.IsAltScreen())
		}
	}
}
