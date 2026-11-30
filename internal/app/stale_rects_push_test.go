package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// A client that retiles a layout the daemon holds has to tell the daemon, or
// every broadcast the daemon makes after that hands the old layout back.
//
// The shape that was met: a pane opened from another pane while the client was
// on a different workspace kept the daemon's raw placement box, and that box
// became the session's rectangle beside the other panes' older tiling. Back on
// that workspace, each broadcast (an agent's state, a title, a cwd) put the
// panes at the daemon's rectangles, the staleness check retiled them, and
// nothing pushed the retile. So the daemon kept the old layout, and the next
// broadcast did it all again: the panes and their shells flipped between two
// sizes about three times a second until the person typed something.
//
// How this could pass without the fix, written down first:
//   - The client could keep the daemon's layout and never retile. The client
//     is checked to end on its own tiling.
//   - The daemon could already hold the tiled layout, so a missing push would
//     not show. The test waits until the daemon holds the stale one first.
//   - The second broadcast could differ from the first in its rectangles too,
//     so it would move nothing whatever the fix does. It is the daemon's own
//     newest state, with only a title changed.

// TestAStaleDaemonLayoutIsReplacedByTheRetile: the daemon holds two panes at a
// two-pane tiling and the third at the placement box, the client retiles the
// three when a broadcast carries them, and the daemon must end up holding the
// client's tiling, so the broadcast after that moves nothing.
//
// NEGATIVE CONTROL: measured. Without the push after the staleness retile in
// ApplyStateSyncFrom, the client retiles but the daemon keeps the stale layout,
// and the wait for the tiled layout times out.
func TestAStaleDaemonLayoutIsReplacedByTheRetile(t *testing.T) {
	prevMotion := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = prevMotion })

	r := newRigSized(t, 3, holderCols, holderRows)
	r.m.UseBSPLayout = true
	r.tile()
	daemon := trackDaemon(r)

	tiled := windowRects(r.m)
	r.m.SyncStateToDaemon()
	daemon.waitFor(t, "the daemon to hold the client's tiling", func(st *session.SessionState) bool {
		return sameRects(stateRects(st), tiled)
	})

	// The stale layout, as a client pushed it: the first two panes at a
	// two-pane tiling, the third at the box a pane is placed in before it is
	// tiled. The client then retiles on its own and pushes nothing, which is
	// where the session stood when the flipping started.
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

	// A broadcast the daemon makes on its own account, carrying the stale
	// layout it holds.
	first := daemon.get()
	first.Windows[0].Title = "agent working"
	if err := r.m.ApplyStateSync(first); err != nil {
		t.Fatalf("apply the first broadcast: %v", err)
	}
	if got := windowRects(r.m); !sameRects(got, tiled) {
		t.Fatalf("the client kept the daemon's stale layout: %s", rects(r.m))
	}
	t.Logf("shells resized by the broadcast that carried the stale layout: %v", resized)
	daemon.waitFor(t, "the daemon to hold the client's retiled layout", func(st *session.SessionState) bool {
		return sameRects(stateRects(st), tiled)
	})

	// The next broadcast says the same thing apart from a title, and must
	// move nothing.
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

// windowRects is every pane's rectangle on the client, by window ID.
func windowRects(m *OS) map[string]layout.Rect {
	out := make(map[string]layout.Rect, len(m.Windows))
	for _, w := range m.Windows {
		out[w.ID] = layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
	}
	return out
}

// stateRects is every pane's rectangle in a state, by window ID.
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
