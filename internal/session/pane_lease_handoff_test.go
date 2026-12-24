//go:build unix

package session

import (
	"testing"

	"golang.org/x/sys/unix"
	"tuios.dev/vt"
)

// TestHandoffKeepsTheSizeBeforeTheViewer: a viewer holds a pane at its own size
// over a live upgrade. When it goes, the pane must return to the size of its
// layout, which only the daemon before the upgrade was told.
func TestHandoffKeepsTheSizeBeforeTheViewer(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess, _, err := d.manager.GetOrCreateSession("size", &SessionConfig{}, 98, 27)
	if err != nil {
		t.Fatal(err)
	}
	old, err := sess.CreatePTY("w", 98, 27, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Resize(98, 27); err != nil {
		t.Fatal(err)
	}
	old.noClients.Store(true)
	if err := old.setViewerLeaseNow("viewer", paneLease{width: 48, height: 50, fit: true}); err != nil {
		t.Fatal(err)
	}
	rec, ok := old.handoffRecord(sess, "w")
	if !ok {
		t.Fatal("the pane has no record")
	}
	if rec.FD, err = unix.Dup(rec.FD); err != nil {
		t.Fatal(err)
	}
	rec.ID, rec.PID = "after-upgrade", 0
	next, err := sess.adoptPTY(rec, WindowState{}, nil, vt.NewWithScrollback(rec.Width, rec.Height, 100))
	if err != nil {
		t.Fatal(err)
	}
	if next.gate != nil {
		t.Cleanup(next.gate.close)
	}
	next.noClients.Store(true)
	if err := next.setViewerLeaseNow("viewer", paneLease{width: 48, height: 50, fit: true}); err != nil {
		t.Fatal(err)
	}
	if err := next.SetLease("viewer", 0, 0); err != nil {
		t.Fatal(err)
	}
	next.applyLeases()
	if w, h := next.Size(); w != 98 || h != 27 {
		t.Errorf("after the viewer left, the pane is %dx%d, want 98x27", w, h)
	}
}
