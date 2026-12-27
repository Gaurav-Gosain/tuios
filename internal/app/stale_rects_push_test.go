package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestAStaleDaemonLayoutIsReplacedByTheRetile: the daemon holds two panes at a
// two-pane tiling and the third at the placement box, the client retiles the
// three when a broadcast carries them, and the daemon must end up holding the
// client's tiling, so the broadcast after that moves nothing.
//
// NEGATIVE CONTROL: measured. Without the push after the staleness retile in
// ApplyStateSyncFrom, the client retiles but the daemon keeps the stale layout,
// and the wait for the tiled layout times out.
func TestAStaleDaemonLayoutIsReplacedByTheRetile(t *testing.T) {
	checkRetile(t, false)
}

// TestRetileWhileTheSizeOwnerLeaves holds the resize until the retile has
// gone out. The next client sets exactly the same size, but the daemon has
// advanced the layout generation and keeps the old rectangles until the
// model takes the resize and pushes again.
func TestRetileWhileTheSizeOwnerLeaves(t *testing.T) {
	checkRetile(t, true)
}

func checkRetile(t *testing.T, leave bool) {
	t.Helper()
	prevMotion := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = prevMotion })

	r := newRigSized(t, 3, holderCols, holderRows)
	if n := r.client.AttachClientCount(); n != 2 {
		t.Fatalf("the bootstrap client was still attached: %d clients", n)
	}
	r.m.UseBSPLayout = true
	r.tile()
	owner := r.ctl
	if leave {
		r.ctl = joinClient(t, r.session, holderCols, holderRows)
		r.watchSessionResize()
	}
	daemon := trackDaemon(r)

	tiled := windowRects(r.m)
	r.m.SyncStateToDaemon()
	daemon.waitFor(t, "the daemon to hold the client's tiling", func(st *session.SessionState) bool {
		return sameRects(stateRects(st), tiled)
	})

	bounds := r.m.GetBSPBounds()
	half := bounds.W / 2
	px, py, pw, ph := r.m.NewWindowPlacement()
	stale := map[string]layout.Rect{
		r.m.Windows[0].ID: {X: bounds.X, Y: bounds.Y, W: half, H: bounds.H},
		r.m.Windows[1].ID: {X: bounds.X + half, Y: bounds.Y, W: bounds.W - half, H: bounds.H},
		r.m.Windows[2].ID: {X: px, Y: py, W: pw, H: ph},
	}
	for _, w := range r.m.Windows {
		s := stale[w.ID]
		w.X, w.Y, w.Width, w.Height = s.X, s.Y, s.W, s.H
	}
	r.m.SyncStateToDaemon()
	daemon.waitFor(t, "the daemon to hold the stale layout", func(st *session.SessionState) bool {
		return sameRects(stateRects(st), stale)
	})
	r.m.TileAllWindows()
	if got := windowRects(r.m); !sameRects(got, tiled) {
		t.Fatalf("setup: the client did not come back to its tiling: %s", rects(r.m))
	}

	var resized []string
	for _, w := range r.m.Windows {
		send, id := w.DaemonResizeFunc, shortID(w.PTYID)
		w.DaemonResizeFunc = func(cols, rows int) error {
			resized = append(resized, fmt.Sprintf("%s=%dx%d", id, cols, rows))
			return send(cols, rows)
		}
	}

	first := daemon.get()
	if leave {
		owner.DetachAndClose()
	}
	first.Windows[0].Title = "agent working"
	if err := r.m.ApplyStateSync(first); err != nil {
		t.Fatalf("apply the first broadcast: %v", err)
	}
	if got := windowRects(r.m); !sameRects(got, tiled) {
		t.Fatalf("the client kept the daemon's stale layout: %s", rects(r.m))
	}
	t.Logf("shells resized by the broadcast that carried the stale layout: %v", resized)
	if !r.client.PredatesOwnPush(first) {
		t.Fatal("the client did not push the retile")
	}
	if leave {
		select {
		case ev := <-r.m.ClientEventChan:
			if ev.Width != holderCols || ev.Height != holderRows || ev.Generation <= r.m.layoutGenApplied {
				t.Fatalf("expected a newer generation at the same size, got %+v", ev)
			}
			r.m.Update(clientEventMsg(ev))
			if r.m.layoutGenPushed != ev.Generation {
				t.Fatalf("the client pushed generation %d, want %d", r.m.layoutGenPushed, ev.Generation)
			}
		case <-time.After(rigWait):
			t.Fatal("the client did not hear that the size owner left")
		}
	}
	daemon.waitFor(t, "the daemon to hold the client's retiled layout", func(st *session.SessionState) bool {
		return sameRects(stateRects(st), tiled)
	})

	resized = nil
	second := daemon.get()
	second.Windows[0].Title = "agent idle"
	if err := r.m.ApplyStateSync(second); err != nil {
		t.Fatalf("apply the second broadcast: %v", err)
	}
	if got := windowRects(r.m); !sameRects(got, tiled) {
		t.Errorf("the second broadcast moved the panes: %s", rects(r.m))
	}
	if len(resized) > 0 {
		t.Errorf("the second broadcast resized shells %v: the daemon still holds a layout the client does not draw", resized)
	}
}

func windowRects(m *OS) map[string]layout.Rect {
	out := make(map[string]layout.Rect, len(m.Windows))
	for _, w := range m.Windows {
		out[w.ID] = layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
	}
	return out
}

func stateRects(st *session.SessionState) map[string]layout.Rect {
	out := make(map[string]layout.Rect, len(st.Windows))
	for _, w := range st.Windows {
		out[w.ID] = layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
	}
	return out
}

func sameRects(a, b map[string]layout.Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for id, r := range a {
		if b[id] != r {
			return false
		}
	}
	return true
}
