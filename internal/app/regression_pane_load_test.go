package app

import (
	"context"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type loadFallbackTap struct {
	ptyID string
}

func (s *loadFallbackTap) Snapshot(id string, state *session.TerminalState) {
	if state == nil {
		s.ptyID = id
	}
}

func (*loadFallbackTap) Output(string, []byte)    {}
func (*loadFallbackTap) Resized(string, int, int) {}

func TestPaneLoadWithoutEarlyScreenTriesLiveOutput(t *testing.T) {
	for _, live := range []bool{true, false} {
		w := newTestWindow(t, "probe-0001", 40, 10)
		m := newTestOS(w)
		if !live {
			w.Workspace++
		}
		m.DaemonClient = session.NewTUIClient()
		m.SubscribedPTYs = make(map[string]bool)
		tap := &loadFallbackTap{}
		m.SetStreamTap(tap)
		m.restoreFromScreens(nil)
		m.applyPaneLoad(paneLoadedMsg{client: m.DaemonClient, ptyID: w.PTYID, err: context.DeadlineExceeded})
		if (tap.ptyID == w.PTYID) != live || m.paneLoadPending(w.PTYID) {
			t.Fatalf("Current workspace %v. The client tried to start output for %q.", live, tap.ptyID)
		}
	}
}
