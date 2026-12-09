package app

import (
	"strings"
	"testing"
)

// TestLockedPaneDrawsLastFrame holds the pane I/O lock across two renders, as
// an output writer does during a flood. The render must not wait for the lock:
// it draws the previous frame, and the first render after the unlock draws the
// newest content.
func TestLockedPaneDrawsLastFrame(t *testing.T) {
	win := newTestWindow(t, "shed-last", 60, 20)
	m := newTestOS(win)

	win.LockIO()
	_, _ = win.Terminal.Write([]byte("FIRSTFRAME"))
	win.UnlockIO()
	win.MarkContentDirty()
	if out := m.renderTerminal(win, false, false); !strings.Contains(out, "FIRSTFRAME") {
		t.Fatalf("setup: the first render lost its content: %q", out)
	}

	win.LockIO()
	_, _ = win.Terminal.Write([]byte("\r\nSECONDFRAME"))
	win.MarkContentDirty()
	for i := range 2 {
		out := m.renderTerminal(win, false, false)
		if !strings.Contains(out, "FIRSTFRAME") || strings.Contains(out, "SECONDFRAME") {
			win.UnlockIO()
			t.Fatalf("render %d under the lock: want the previous frame, got %q", i, out)
		}
	}
	win.UnlockIO()

	if out := m.renderTerminal(win, false, false); !strings.Contains(out, "SECONDFRAME") {
		t.Fatalf("the first render after the unlock did not draw the newest content: %q", out)
	}
}

// TestLockedPaneDrawsClearedFrame clears a pane and then holds its I/O lock,
// as a program does that clears the screen and starts a flood. The render
// under the lock must draw the cleared pane, not the content from before the
// clear.
func TestLockedPaneDrawsClearedFrame(t *testing.T) {
	win := newTestWindow(t, "shed-blank", 60, 20)
	m := newTestOS(win)

	win.LockIO()
	_, _ = win.Terminal.Write([]byte("OLDCONTENT"))
	win.UnlockIO()
	win.MarkContentDirty()
	if out := m.renderTerminal(win, false, false); !strings.Contains(out, "OLDCONTENT") {
		t.Fatalf("setup: the first render lost its content: %q", out)
	}

	win.LockIO()
	_, _ = win.Terminal.Write([]byte("\x1b[2J\x1b[H"))
	win.UnlockIO()
	win.MarkContentDirty()
	if out := m.renderTerminal(win, false, false); !isBlankRender(out) {
		t.Fatalf("setup: the render after the clear is not blank: %q", out)
	}

	win.LockIO()
	_, _ = win.Terminal.Write([]byte("FLOODLINE"))
	win.MarkContentDirty()
	out := m.renderTerminal(win, false, false)
	win.UnlockIO()
	if strings.Contains(out, "OLDCONTENT") {
		t.Fatalf("the render under the lock drew the content from before the clear: %q", out)
	}
}
