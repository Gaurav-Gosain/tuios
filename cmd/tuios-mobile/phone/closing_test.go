//go:build mygo0

package phone

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (b *splitBackend) closed() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.shut)
}

func closeView(t *testing.T, wide bool) (*App, *splitBackend, *ui.Tester, func(time.Duration)) {
	t.Helper()
	a, b, tt := splitView(t, wide)
	if !wide {
		b.mu.Lock()
		b.split = map[string]any{}
		b.mu.Unlock()
		a.listGen++
	}
	now := time.Now()
	a.Now = func() time.Time { return now }
	until(t, tt, "the close button does not show", func() bool { _, ok := tt.Access("Close api"); return ok })
	return a, b, tt, func(d time.Duration) {
		now = now.Add(d)
		tt.Advance(d)
		frames(tt)
	}
}

// TestCloseIsOneTapWithUndo: one tap takes the pane away, and its program runs
// until the time for Undo is over. Undo brings the pane back.
func TestCloseIsOneTapWithUndo(t *testing.T) {
	for name, wide := range map[string]bool{"phone": false, "tablet": true} {
		t.Run(name, func(t *testing.T) {
			a, b, tt, pass := closeView(t, wide)
			if n, _ := tt.Access("Close api"); n.Bounds.W < 44 || n.Bounds.H < 44 {
				t.Fatalf("the button is %v", n.Bounds)
			}
			gone := func() bool { _, ok := tt.Access("Close api"); return !ok }
			click(t, tt, "Close api")
			until(t, tt, "the pane does not go", func() bool { pass(50 * time.Millisecond); return gone() })
			if !tt.HasText("Closed api.") || len(b.closed()) > 0 {
				t.Fatalf("the app closed %q and says %q", b.closed(), tt.Texts())
			}
			h := tt.Image().Bounds().Dy()
			tt.SetInsets(24, 0, 300, 0)
			frames(tt)
			if n, _ := tt.Access("Undo"); n.Bounds.H == 0 || n.Bounds.Y+n.Bounds.H > float32(h-300) {
				t.Fatalf("the keyboard hides Undo at %v", n.Bounds)
			}
			tt.SetInsets(0, 0, 0, 0)
			frames(tt)
			click(t, tt, "Undo")
			until(t, tt, "Undo does not bring the pane back", func() bool { pass(50 * time.Millisecond); return !gone() })
			pass(closeWait + time.Second)
			if len(b.closed()) > 0 || a.closing != nil {
				t.Fatalf("the app closed %q after Undo", b.closed())
			}
			click(t, tt, "Close api")
			until(t, tt, "the pane does not go", func() bool { pass(50 * time.Millisecond); return gone() })
			pass(closeWait)
			until(t, tt, "the pane does not close", func() bool { return slices.Equal(b.closed(), []string{"api"}) })
			if tt.HasText("Closed api.") {
				t.Fatal("Undo still shows after the close")
			}
		})
	}
}

// TestSecondCloseEndsTheFirst: Undo is for the last close. The one before it
// is final then, and no pane shows again.
func TestSecondCloseEndsTheFirst(t *testing.T) {
	_, b, tt, pass := closeView(t, true)
	click(t, tt, "Close logs")
	until(t, tt, "logs does not go", func() bool { pass(50 * time.Millisecond); _, ok := tt.Access("Close logs"); return !ok })
	click(t, tt, "Close api")
	until(t, tt, "the first close does not end", func() bool { pass(10 * time.Millisecond); return slices.Equal(b.closed(), []string{"logs"}) })
	if !tt.HasText("Closed api.") || tt.HasText("Closed logs.") {
		t.Fatal(tt.Texts())
	}
}

// TestNoCloseWithoutTheRight: a device that may not close panes has no button.
func TestNoCloseWithoutTheRight(t *testing.T) {
	r := emptySession(t, 1280, 800, []string{"open"}, dc.WindowRow{ID: "w1", Title: "one"}, dc.WindowRow{ID: "w2", Title: "two"})
	r.b.machine.Rights.May["write"] = false
	r.wait("the panes do not show", func() bool { return r.shows("terminal-w1") || r.tt.HasText("one") })
	if _, ok := r.tt.Access("Close one"); ok {
		t.Fatal("the app shows a close button")
	}
}
