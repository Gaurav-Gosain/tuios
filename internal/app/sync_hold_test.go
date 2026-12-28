package app

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

func paintCompleteFrame(t *testing.T, win *terminal.Window) {
	t.Helper()
	win.LockIO()
	_, _ = win.Terminal.Write([]byte("\x1b[H\x1b[2JOLDLINEONE\r\nOLDLINETWO"))
	win.UnlockIO()
	win.MarkContentDirty()
}

func applyHalfUpdate(t *testing.T, win *terminal.Window) {
	t.Helper()
	win.LockIO()
	_, _ = win.Terminal.Write([]byte("\x1b[?2026h\x1b[H\x1b[2JNEWLINEONE"))
	win.UnlockIO()
	win.MarkContentDirty()
	if !win.Terminal.IsSyncActive() {
		t.Fatal("setup: the guest's synchronized update is not open")
	}
}

func closeUpdate(t *testing.T, win *terminal.Window) {
	t.Helper()
	win.LockIO()
	_, _ = win.Terminal.Write([]byte("\r\nNEWLINETWO\x1b[?2026l"))
	win.UnlockIO()
	win.MarkContentDirty()
	if win.Terminal.IsSyncActive() {
		t.Fatal("setup: the synchronized update did not close")
	}
}

var invalidations = []struct {
	name string
	do   func(*terminal.Window)
}{
	{"MarkPositionDirty", func(w *terminal.Window) { w.MarkPositionDirty() }},
	{"InvalidateCache", func(w *terminal.Window) { w.InvalidateCache() }},
	{"resize", func(w *terminal.Window) { w.MarkPositionDirty(); w.MarkContentDirty() }},
}

// TestSyncHoldSurvivesCacheInvalidation is the defect. With a cached layer to
// hold, the renderer honours the guest's open update. The layer is not the
// guest's state though, it is tuios's, and any layout action drops it. The
// frame composed next reads the emulator mid-update and presents half of it.
func TestSyncHoldSurvivesCacheInvalidation(t *testing.T) {
	for _, inv := range invalidations {
		for _, focused := range []bool{true, false} {
			name := inv.name
			if !focused {
				name += "/unfocused"
			}
			t.Run(name, func(t *testing.T) {
				win := newTestWindow(t, "sync-hold-0001", 60, 20)
				m := newTestOS(win)

				paintCompleteFrame(t, win)
				if out := m.renderTerminal(win, focused, false); !strings.Contains(out, "OLDLINETWO") {
					t.Fatalf("setup: complete frame did not render: %q", out)
				}

				applyHalfUpdate(t, win)
				inv.do(win)

				got := m.renderTerminal(win, focused, false)
				if strings.Contains(got, "NEWLINEONE") {
					t.Errorf("presented the guest's half-drawn frame after %s:\n%q", inv.name, got)
				}
				if !strings.Contains(got, "OLDLINETWO") {
					t.Errorf("dropped the last complete frame after %s:\n%q", inv.name, got)
				}

				closeUpdate(t, win)
				got = m.renderTerminal(win, focused, false)
				if !strings.Contains(got, "NEWLINEONE") || !strings.Contains(got, "NEWLINETWO") {
					t.Errorf("the closed update never reached the screen:\n%q", got)
				}
				if strings.Contains(got, "OLDLINETWO") {
					t.Errorf("still serving the held frame after the update closed:\n%q", got)
				}
			})
		}
	}
}

// TestComposedFrameHoldsThroughRetile is the same defect one level up, on the
// bytes the host is actually handed: a retile lands between the guest opening
// its update and the frame being composed.
func TestComposedFrameHoldsThroughRetile(t *testing.T) {
	win, m := composedPane(t, "sync-hold-0003")

	paintCompleteFrame(t, win)
	if frame := composedFrame(m); !strings.Contains(frame, "OLDLINETWO") {
		t.Fatalf("setup: complete frame did not compose:\n%s", frame)
	}

	applyHalfUpdate(t, win)
	win.MarkPositionDirty()
	win.MarkContentDirty()

	frame := composedFrame(m)
	if strings.Contains(frame, "NEWLINEONE") {
		t.Errorf("composed a frame from the middle of the guest's update:\n%s", frame)
	}
	if !strings.Contains(frame, "OLDLINETWO") {
		t.Errorf("composed frame lost the last complete one:\n%s", frame)
	}

	closeUpdate(t, win)
	frame = composedFrame(m)
	if !strings.Contains(frame, "NEWLINETWO") {
		t.Errorf("the closed update never composed:\n%s", frame)
	}
}

// TestFullscreenFastPathHoldsMidUpdate covers the other way a frame reaches the
// host. A lone pane filling the screen skips the compositor entirely, so it used
// to be disqualified from the fast path for the whole length of every
// synchronized update just to inherit the compositor's hold. The hold now lives
// where the emulator is read, so the fast path keeps it and keeps the pane.
func TestFullscreenFastPathHoldsMidUpdate(t *testing.T) {
	win, m := composedPane(t, "sync-hold-0004")
	win.Width, win.Height = m.GetRenderWidth(), m.GetUsableHeight()
	win.Resize(win.Width, win.Height)
	if _, ok := m.fullscreenFastWindow(); !ok {
		t.Skip("layout defaults do not put this pane on the fast path")
	}

	paintCompleteFrame(t, win)
	if frame := ansi.Strip(string(m.composeView())); !strings.Contains(frame, "OLDLINETWO") {
		t.Fatalf("setup:\n%s", frame)
	}

	applyHalfUpdate(t, win)
	if _, ok := m.fullscreenFastWindow(); !ok {
		t.Fatal("an open synchronized update still disqualifies the fast path")
	}

	frame := ansi.Strip(string(m.composeView()))
	if strings.Contains(frame, "NEWLINEONE") {
		t.Errorf("the fast path composed a frame from the middle of the update:\n%s", frame)
	}
	if !strings.Contains(frame, "OLDLINETWO") {
		t.Errorf("the fast path lost the last complete frame:\n%s", frame)
	}

	closeUpdate(t, win)
	if frame := ansi.Strip(string(m.composeView())); !strings.Contains(frame, "NEWLINETWO") {
		t.Errorf("the closed update never reached the fast path's frame:\n%s", frame)
	}
}

func composedPane(t *testing.T, id string) (*terminal.Window, *OS) {
	t.Helper()
	win := newTestWindow(t, id, 60, 20)
	m := newNarrowOS(t, 120, 40)
	m.CurrentWorkspace = 0
	win.Workspace = 0
	win.X, win.Y = 0, m.GetTopMargin()
	m.Windows = []*terminal.Window{win}
	m.FocusedWindow = 0
	return win, m
}

func composedFrame(m *OS) string {
	return ansi.Strip(lipgloss.Sprint(m.GetCanvas(true).Render()))
}

func ageHold(win *terminal.Window) {
	win.SyncHoldSince = time.Now().Add(-2 * vt.SyncMaxHold)
	win.MarkContentDirty()
}

func sitIdle() {
	time.Sleep(vt.SyncMaxHold + 100*time.Millisecond)
}

func cellsFrame(m *OS, win *terminal.Window) string {
	win.MarkContentDirty()
	c, _ := m.composeFrameParts()
	var b strings.Builder
	cl := c.testLines()
	for y := range cl {
		for x := range cl[y] {
			b.WriteString(cl[y][x].Content)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestSyncHoldEndsWithAStaleFrame is the bound on the hold. The emulator ends
// one open update after vt.SyncMaxHold, but a guest whose updates follow each
// other without a gap opens a new one at every read, so the emulator reports
// an update open for as long as the guest writes. The hold must not last longer
// than vt.SyncMaxHold: the pane shows the guest's current state. The first half
// is a hold that has just begun still holding.
func TestSyncHoldEndsWithAStaleFrame(t *testing.T) {
	for _, focused := range []bool{true, false} {
		t.Run(fmt.Sprintf("focused=%v", focused), func(t *testing.T) {
			win := newTestWindow(t, "sync-hold-0005", 60, 20)
			m := newTestOS(win)

			paintCompleteFrame(t, win)
			if out := m.renderTerminal(win, focused, false); !strings.Contains(out, "OLDLINETWO") {
				t.Fatalf("setup: complete frame did not render: %q", out)
			}
			applyHalfUpdate(t, win)
			if got := m.renderTerminal(win, focused, false); strings.Contains(got, "NEWLINEONE") {
				t.Fatalf("a hold that has just begun did not hold:\n%q", got)
			}

			ageHold(win)
			if !win.Terminal.IsSyncActive() {
				t.Fatal("setup: the guest's update is no longer open")
			}
			if got := m.renderTerminal(win, focused, false); !strings.Contains(got, "NEWLINEONE") {
				t.Errorf("held the frame longer than vt.SyncMaxHold:\n%q", got)
			}
		})
	}
}

// TestComposedFrameEndsAStaleHold is the same bound on the frame the host is
// handed, which the compositor's layer hold can serve without reading the
// window again.
func TestComposedFrameEndsAStaleHold(t *testing.T) {
	win, m := composedPane(t, "sync-hold-0006")

	paintCompleteFrame(t, win)
	if frame := composedFrame(m); !strings.Contains(frame, "OLDLINETWO") {
		t.Fatalf("setup: complete frame did not compose:\n%s", frame)
	}
	applyHalfUpdate(t, win)
	if frame := composedFrame(m); strings.Contains(frame, "NEWLINEONE") {
		t.Fatalf("a hold that has just begun did not hold:\n%s", frame)
	}

	ageHold(win)
	if frame := composedFrame(m); !strings.Contains(frame, "NEWLINEONE") {
		t.Errorf("held the layer longer than vt.SyncMaxHold:\n%s", frame)
	}
}

// TestDirectPaneEndsAStaleHold is the same bound on a pane drawn from its
// emulator's cells (pane_cells.go), which holds the cells it drew last rather
// than SyncHoldContent.
func TestDirectPaneEndsAStaleHold(t *testing.T) {
	m, win := fastPathOS(t, "bottom")
	m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})

	paintCompleteFrame(t, win)
	d := m.chooseDirectPane()
	if d.w == nil {
		t.Fatal("setup: the lone pane is not drawn from its cells")
	}
	d.release()
	if got := cellsFrame(m, win); !strings.Contains(got, "OLDLINETWO") {
		t.Fatalf("setup: complete frame did not compose:\n%s", got)
	}
	applyHalfUpdate(t, win)
	if got := cellsFrame(m, win); strings.Contains(got, "NEWLINEONE") || !strings.Contains(got, "OLDLINETWO") {
		t.Fatalf("a hold that has just begun did not hold:\n%s", got)
	}

	ageHold(win)
	if got := cellsFrame(m, win); !strings.Contains(got, "NEWLINEONE") {
		t.Errorf("held the cells longer than vt.SyncMaxHold:\n%s", got)
	}
}

// TestSyncHoldAfterAnIdlePane is where the bound starts. A pane that sits quiet
// for longer than vt.SyncMaxHold and then gets a synchronized redraw must hold
// its last complete frame: the bound counts from when the hold begins, not from
// when the held frame was drawn. The pane has held an update before, so the
// render that sees that update closed must also clear the clock.
func TestSyncHoldAfterAnIdlePane(t *testing.T) {
	for _, focused := range []bool{true, false} {
		t.Run(fmt.Sprintf("focused=%v", focused), func(t *testing.T) {
			win := newTestWindow(t, "sync-hold-0007", 60, 20)
			m := newTestOS(win)

			paintCompleteFrame(t, win)
			if out := m.renderTerminal(win, focused, false); !strings.Contains(out, "OLDLINETWO") {
				t.Fatalf("setup: complete frame did not render: %q", out)
			}
			applyHalfUpdate(t, win)
			if got := m.renderTerminal(win, focused, false); strings.Contains(got, "NEWLINEONE") {
				t.Fatalf("setup: the first update was not held:\n%q", got)
			}
			closeUpdate(t, win)
			if got := m.renderTerminal(win, focused, false); !strings.Contains(got, "NEWLINETWO") {
				t.Fatalf("setup: the closed update did not render:\n%q", got)
			}

			sitIdle()
			applyHalfUpdate(t, win)
			if got := m.renderTerminal(win, focused, false); !strings.Contains(got, "NEWLINETWO") {
				t.Errorf("presented the half-drawn frame of an update opened after the pane sat idle:\n%q", got)
			}
		})
	}
}

// TestComposedFrameHoldsAfterAnIdlePane is the same start of the bound on the
// compositor's layer hold.
func TestComposedFrameHoldsAfterAnIdlePane(t *testing.T) {
	win, m := composedPane(t, "sync-hold-0008")

	paintCompleteFrame(t, win)
	if frame := composedFrame(m); !strings.Contains(frame, "OLDLINETWO") {
		t.Fatalf("setup: complete frame did not compose:\n%s", frame)
	}
	applyHalfUpdate(t, win)
	if frame := composedFrame(m); strings.Contains(frame, "NEWLINEONE") {
		t.Fatalf("setup: the first update was not held:\n%s", frame)
	}
	closeUpdate(t, win)
	if frame := composedFrame(m); !strings.Contains(frame, "NEWLINETWO") {
		t.Fatalf("setup: the closed update did not compose:\n%s", frame)
	}

	sitIdle()
	applyHalfUpdate(t, win)
	if frame := composedFrame(m); !strings.Contains(frame, "NEWLINETWO") {
		t.Errorf("composed the half-drawn frame of an update opened after the pane sat idle:\n%s", frame)
	}
}

// TestDirectPaneHoldsAfterAnIdlePane is the same start of the bound on a pane
// drawn from its emulator's cells.
func TestDirectPaneHoldsAfterAnIdlePane(t *testing.T) {
	m, win := fastPathOS(t, "bottom")
	m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})

	paintCompleteFrame(t, win)
	d := m.chooseDirectPane()
	if d.w == nil {
		t.Fatal("setup: the lone pane is not drawn from its cells")
	}
	d.release()
	if got := cellsFrame(m, win); !strings.Contains(got, "OLDLINETWO") {
		t.Fatalf("setup: complete frame did not compose:\n%s", got)
	}
	applyHalfUpdate(t, win)
	if got := cellsFrame(m, win); strings.Contains(got, "NEWLINEONE") || !strings.Contains(got, "OLDLINETWO") {
		t.Fatalf("setup: the first update was not held:\n%s", got)
	}
	closeUpdate(t, win)
	if got := cellsFrame(m, win); !strings.Contains(got, "NEWLINETWO") {
		t.Fatalf("setup: the closed update did not compose:\n%s", got)
	}

	sitIdle()
	applyHalfUpdate(t, win)
	if got := cellsFrame(m, win); !strings.Contains(got, "NEWLINETWO") {
		t.Errorf("drew the half-drawn cells of an update opened after the pane sat idle:\n%s", got)
	}
}

func TestDirectPaneHoldsSnapshotAcrossLayerChanges(t *testing.T) {
	m, win := fastPathOS(t, "bottom")
	m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
	paintCompleteFrame(t, win)
	if got := cellsFrame(m, win); !strings.Contains(got, "OLDLINETWO") || !m.hasSnap(win) {
		t.Fatalf("missing the complete pane snapshot:\n%s", got)
	}
	applyHalfUpdate(t, win)
	m.PrefixActive = true
	cellsFrame(m, win)
	m.PrefixActive = false
	if got := cellsFrame(m, win); strings.Contains(got, "NEWLINEONE") || !strings.Contains(got, "OLDLINETWO") {
		t.Fatalf("the pane lost its complete frame after the prefix menu closed:\n%s", got)
	}
	closeUpdate(t, win)
	if got := cellsFrame(m, win); !strings.Contains(got, "NEWLINETWO") {
		t.Fatalf("the pane did not show the closed update:\n%s", got)
	}
}

func TestDirectPaneHoldsThroughFrameRelease(t *testing.T) {
	m, win := fastPathOS(t, "bottom")
	m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
	paintCompleteFrame(t, win)
	keyFrame(m)
	if !m.hasSnap(win) {
		t.Fatal("the pane has no snapshot")
	}
	m.releaseFrameBuffers()
	if m.renderCanvas != nil || m.direct.draws[win.ID].snap != nil {
		t.Fatal("the idle client kept its frame buffers")
	}
	applyHalfUpdate(t, win)
	if got := cellsFrame(m, win); strings.Contains(got, "NEWLINEONE") || !strings.Contains(got, "OLDLINETWO") {
		t.Fatalf("the pane lost its complete frame after the release:\n%s", got)
	}
	closeUpdate(t, win)
	if got := cellsFrame(m, win); !strings.Contains(got, "NEWLINETWO") {
		t.Fatalf("the pane did not show the closed update:\n%s", got)
	}
}
