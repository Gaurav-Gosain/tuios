package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestRemoteResizeDoesNotWaitForSizeEcho checks that a sole remote client
// sends the new size of its panes with its own resize, and that a client that
// shares the session waits for the size the daemon settles. The size is read
// over the client's own connection, so the daemon has taken each resize the
// client sent before the read.
func TestRemoteResizeDoesNotWaitForSizeEcho(t *testing.T) {
	for _, tc := range []struct {
		name             string
		shared, restored bool
	}{
		{name: "alone"},
		{name: "first after restore", restored: true},
		{name: "shared", shared: true},
		{name: "shared after restore", shared: true, restored: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := tc.shared
			r := newRig(t, 1)
			if !shared {
				if err := r.ctl.Detach(); err != nil {
					t.Fatal(err)
				}
				_ = r.ctl.Close()
			}
			r.ctl = r.client
			m := r.m
			m.AttachedHost = "far"
			m.sessionClients = 1
			if shared {
				m.sessionClients = 2
			}
			m.RestoredFromState = tc.restored
			m.startupApplied = true
			_ = m.DisableAnimations()
			r.tile()
			m.CompleteAllAnimations()
			m.SyncDaemonPTYDimensions()
			w := m.Windows[0]
			before := w.ContentWidth()
			m.Update(tea.WindowSizeMsg{Width: rigCols + 20, Height: rigRows})
			want := before + 20
			if shared {
				want = before
			}
			if got := w.ContentWidth(); got != want {
				t.Fatalf("Before the daemon reply, pane width = %d, want %d", got, want)
			}
			if got, _ := r.ptySize(w.PTYID); got != want {
				t.Fatalf("Before the daemon reply, PTY width = %d, want %d", got, want)
			}
		})
	}
}
