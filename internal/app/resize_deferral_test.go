package app

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func newDeferralOS(t *testing.T, width, height, windows int) *OS {
	t.Helper()

	prevAnim := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = prevAnim })

	m := &OS{
		Settings:         config.Global,
		NumWorkspaces:    9,
		CurrentWorkspace: 1,
		WorkspaceFocus:   make(map[int]int),
		PendingResizes:   make(map[string][2]int),
		Width:            width,
		Height:           height,
		AutoTiling:       true,
		UseBSPLayout:     true,
		FocusedWindow:    0,
	}
	for i := range windows {
		m.Windows = append(m.Windows, newDeferralWindow(t, fmt.Sprintf("win-%036d", i+1)))
	}
	m.TileAllWindows()
	return m
}

func newDeferralWindow(t *testing.T, id string) *terminal.Window {
	t.Helper()
	ptyDataChan := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-ptyDataChan:
			case <-done:
				return
			}
		}
	}()
	t.Cleanup(func() { close(done) })

	win := terminal.NewDaemonWindow(id, "test", 0, 0, 10, 5, 0, "pty-"+id, ptyDataChan, config.DefaultScrollbackLines)
	if win == nil {
		t.Fatal("NewDaemonWindow returned nil")
	}
	win.Workspace = 1
	t.Cleanup(func() { win.Close() })
	return win
}

func tiledRects(m *OS) []*terminal.Window {
	var out []*terminal.Window
	for _, w := range m.Windows {
		if w.Workspace == m.CurrentWorkspace && !w.Minimized && !w.IsFloating {
			out = append(out, w)
		}
	}
	return out
}

func assertNoOverlap(t *testing.T, m *OS, when string) {
	t.Helper()
	wins := tiledRects(m)
	for i := range wins {
		for j := i + 1; j < len(wins); j++ {
			a, b := wins[i], wins[j]
			ox := min(a.X+a.Width, b.X+b.Width) - max(a.X, b.X)
			oy := min(a.Y+a.Height, b.Y+b.Height) - max(a.Y, b.Y)
			if ox > 0 && oy > 0 {
				t.Errorf("%s: %s (%d,%d %dx%d) overlaps %s (%d,%d %dx%d) by %dx%d",
					when, a.ID, a.X, a.Y, a.Width, a.Height,
					b.ID, b.X, b.Y, b.Width, b.Height, ox, oy)
			}
		}
	}
}

// TestDroppedSettleDoesNotWedgeTheLayout is the regression test for the
// reported defect: tiled mode showing panes at stale, overlapping positions.
//
// A terminal resize sets viewportResizing and arms a settle to clear it. If
// that settle never arrives (Update recovers a panic and returns a nil
// command, taking the settle with it, or the message is otherwise lost), the
// flag stayed set for the rest of the session. Every later retile then
// took the "place directly, resize visually only" branch and recorded its work
// in PendingResizes for a drain that would never happen, so no pane ever got a
// real size again.
func TestDroppedSettleDoesNotWedgeTheLayout(t *testing.T) {
	m := newDeferralOS(t, 120, 40, 2)

	m.Width, m.Height = 100, 30
	m.viewportResizing = true
	m.viewportResizeGen++
	m.noteResizeStep(time.Now())
	m.TileAllWindows()

	if !m.viewportResizing {
		t.Fatal("deferral should be live immediately after a resize")
	}

	m.noteResizeStep(time.Now().Add(-2 * resizeDeferralTimeout))
	m.lastPointerAt = time.Now().Add(-2 * resizeDeferralTimeout)

	w := newDeferralWindow(t, "win-00000000000000000000000000000new")
	m.Windows = append(m.Windows, w)
	m.AddWindowToBSPTree(w)

	if m.viewportResizing {
		t.Error("viewportResizing still set after a structural layout change")
	}
	if len(m.PendingResizes) != 0 {
		t.Errorf("PendingResizes still holds %d entries; the deferred work was never drained", len(m.PendingResizes))
	}
	assertNoOverlap(t, m, "after opening a window on a wedged deferral")

	for _, win := range tiledRects(m) {
		if win.Width <= 0 || win.Height <= 0 {
			t.Errorf("%s has degenerate size %dx%d", win.ID, win.Width, win.Height)
		}
		if win.X+win.Width > m.GetRenderWidth()+1 {
			t.Errorf("%s (x=%d w=%d) overruns the %d-column viewport", win.ID, win.X, win.Width, m.GetRenderWidth())
		}
	}
}

// TestAHostResizeDuringASlideResizesThePane: a pane slides to a tile of its own
// width and height and loses its border on the way. Its guest gets the size
// inside the new border when the slide lands. A host resize that cuts the slide
// short owes the guest that size.
//
// Negative control: with sliding cut from the condition in ApplyBSPLayout, the
// emulator stays two cells short both ways.
func TestAHostResizeDuringASlideResizesThePane(t *testing.T) {
	m := newDeferralOS(t, 120, 40, 2)
	m.SharedBorders, m.Settings.SharedBorders = true, true
	m.TileAllWindows()
	w := m.Windows[1]
	w.SetTiled(false)
	w.X -= 3

	m.Settings.Motion = config.MotionFull
	m.TileAllWindows()
	if m.snapInFlight(w) == nil || !w.Tiled || w.Terminal.Width() == w.ContentWidth() {
		t.Fatalf("the pane does not slide out of its border: tiled %v, emulator %d, content %d", w.Tiled, w.Terminal.Width(), w.ContentWidth())
	}

	m.viewportResizing = true
	m.noteResizeStep(time.Now())
	m.TileAllWindows()
	m.endResizeDeferral()
	aw, ah := w.AnnouncedSize()
	if ew, eh, cw, ch := w.Terminal.Width(), w.Terminal.Height(), w.ContentWidth(), w.ContentHeight(); ew != cw || eh != ch || aw != cw || ah != ch {
		t.Errorf("the emulator is %dx%d and the guest was told %dx%d, want %dx%d", ew, eh, aw, ah, cw, ch)
	}
}

// TestLostMouseReleaseDoesNotFreezePaneContent covers the other half of the
// same class: a drag whose release is lost (a browser pointer that left the
// tab) leaves IsBeingManipulated set, and that flag makes a pane render its
// cached frame forever.
func TestLostMouseReleaseDoesNotFreezePaneContent(t *testing.T) {
	m := newDeferralOS(t, 120, 40, 2)

	m.Dragging = true
	m.InteractionMode = true
	m.Windows[0].IsBeingManipulated = true

	m.clearStaleManipulation()
	if !m.Windows[0].IsBeingManipulated {
		t.Fatal("manipulation flag cleared while a drag was still in progress")
	}

	m.Dragging = false
	m.InteractionMode = false

	m.clearStaleManipulation()
	if m.Windows[0].IsBeingManipulated {
		t.Error("IsBeingManipulated still set with no drag or resize in progress")
	}
	if !m.Windows[0].ContentDirty {
		t.Error("the pane was not marked dirty, so it would keep serving its cached frame")
	}
}

// TestGestureCannotSurviveAFrameWithNoButtonHeld pins the backstop for the
// resize that got stuck: however the release goes missing, the next frame with
// no button held ends the gesture and clears every flag it set.
func TestGestureCannotSurviveAFrameWithNoButtonHeld(t *testing.T) {
	m := newDeferralOS(t, 120, 40, 2)

	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 10, Y: 10})
	m.Resizing = true
	m.BorderResizing = true
	m.BorderResizeEdge = BorderEdgeRight
	m.InteractionMode = true
	m.Windows[0].IsBeingManipulated = true

	m.endGestureWithoutButton()
	if !m.Resizing {
		t.Fatal("a frame during the drag ended the resize while the button was still held")
	}

	m.pointerDown = false
	m.endGestureWithoutButton()

	if m.Resizing || m.BorderResizing {
		t.Errorf("resize survived a frame with no button held (resizing=%v border=%v)", m.Resizing, m.BorderResizing)
	}
	if m.BorderResizeEdge != BorderEdgeNone {
		t.Errorf("BorderResizeEdge = %v, want BorderEdgeNone", m.BorderResizeEdge)
	}
	if m.InteractionMode {
		t.Error("InteractionMode survived a frame with no button held")
	}
	if m.Windows[0].IsBeingManipulated {
		t.Error("the pane is still frozen at its cached frame")
	}
}
