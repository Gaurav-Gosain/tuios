package tuie2e

import (
	"fmt"
	"strings"
	"syscall"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestPaneViewGrowsAZoomedPane is #3189: a pane that is zoomed takes the
// whole size of the pane-view that follows it, also past the layout of the
// client that shows the session, and goes back when the zoom ends or the
// viewer leaves.
//
// How it could pass wrongly, written down first:
//   - The client could be gone, so the viewer decides anyway. The client
//     stays attached to the end and the same viewer cannot grow the pane
//     before the zoom.
//   - The size could be left over from the viewer. The two ways back are read
//     against the sizes the client gave the pane before.
//
// Negative control: with the zoomed case cut from leasedSizeLocked, the pane
// stays at the client's rows and the test fails at "zoomed, a tall viewer".
func TestPaneViewGrowsAZoomedPane(t *testing.T) {
	base, win := pvSession(t, "pvz")
	if out, err := tuiosCLI(t, base, "new-window", "side", "-s", "pvz", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v: %s", err, out)
	}
	client := attachIn(t, base, "pvz", startOpts{cols: 100, rows: 30})
	enableTiling(t, client)
	waitWindowCount(t, client, 2, "the client shows both panes")
	tiled := pvPaneSize(t, base, "pvz", win)
	zoom := func(how string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, "zoom-window", "-s", "pvz", "-w", win, how); err != nil {
			t.Fatalf("zoom-window %s: %v: %s", how, err, out)
		}
	}
	zoom("--on")
	var zoomed string
	waitUntil(t, "the zoom never grew the pane", uiTimeout, func() (bool, string) {
		zoomed = pvPaneSize(t, base, "pvz", win)
		return zoomed != tiled, zoomed
	})
	zoom("--off")
	waitPaneSize(t, base, "pvz", win, tiled, "the zoom ended")

	phone := startFakeTerm(t, base, 48, 50, fakeTermOpts{bg: "rgb:0000/0000/0000"}, "pane-view", "-s", "pvz", "-w", win)
	rows, _, _ := strings.Cut(tiled, " ")
	waitPaneSize(t, base, "pvz", win, rows+" 48", "not zoomed, a tall viewer only narrows the pane")

	zoom("--on")
	waitPaneSize(t, base, "pvz", win, "50 48", "zoomed, a tall viewer")
	pvSend(t, base, "pvz", win, "clear; seq 1 45")
	waitScreen(t, client, "the client does not crop the zoomed pane to its top rows", "│1 ", "│26 ")
	saveArtifact(t, client, artifactDir(t), "zoomed-tall")
	for _, s := range [][2]int{{48, 22}, {130, 50}, {48, 50}} {
		if err := phone.pty.Resize(s[0], s[1]); err != nil {
			t.Fatalf("resize: %v", err)
		}
		waitPaneSize(t, base, "pvz", win, fmt.Sprintf("%d %d", s[1], s[0]), "zoomed, the viewer changed its size")
	}

	zoom("--off")
	waitPaneSize(t, base, "pvz", win, rows+" 48", "the zoom ended with the viewer still there")
	zoom("--on")
	waitPaneSize(t, base, "pvz", win, "50 48", "zoomed again")
	_ = phone.cmd.Process.Signal(syscall.SIGTERM)
	waitPaneSize(t, base, "pvz", win, zoomed, "the viewer left a zoomed pane")
	sendKeys(t, client, tuitest.Enter)
	waitWindowCount(t, client, 2, "the client is still attached")
}
