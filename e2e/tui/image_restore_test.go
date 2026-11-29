package tuie2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/vt"
)

// Sixel images and kitty images drawn with Unicode placeholder cells after a
// session switch, the yazi preview of #2616. The snapshot a client restores
// a pane from holds cells: the marker cells of a sixel image named no image,
// and the daemon's emulator had dropped the placeholder cells, so both
// pictures were gone after a switch back, where a kitty image placed at the
// cursor came back (TestKittyImageComesBackAfterLeavingThePane).

// switchAwayAndBack switches the client on session main to other and back,
// and waits for the pane's text to return.
func switchAwayAndBack(t *testing.T, base string, term *tuitest.Terminal, text string) {
	t.Helper()
	if out, err := tuiosCLI(t, base, "switch-session", "-s", "main", "other"); err != nil {
		t.Fatalf("switch to other: %v: %s", err, out)
	}
	clientShows(t, base, "other")
	if out, err := tuiosCLI(t, base, "switch-session", "-s", "other", "main"); err != nil {
		t.Fatalf("switch back to main: %v: %s", err, out)
	}
	clientShows(t, base, "main")
	if err := term.WaitForText(text, uiTimeout); err != nil {
		t.Fatalf("the pane's text did not come back: %v\n%s", err, term.Snapshot())
	}
}

// newMainAndOther starts a daemon with the sessions main and other.
func newMainAndOther(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	for _, name := range []string{"main", "other"} {
		if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
			t.Fatalf("create %s: %v: %s", name, err, out)
		}
	}
	return base
}

// TestSixelImageComesBackAfterASessionSwitch: a sixel picture in a pane is on
// the host again, every cell of it and at its place, after the client
// switches to another session and back.
func TestSixelImageComesBackAfterASessionSwitch(t *testing.T) {
	base := newMainAndOther(t)
	host := newSixelHost(true, false)
	term := attachIn(t, base, "main", startOpts{cols: 120, rows: 40, out: host, env: []string{"TUIOS_CELL_SIZE=10x20", "TUIOS_KITTY_GRAPHICS=0"}})
	host.answer(term)
	clientShows(t, base, "main")
	enterTerminalMode(t, term)

	f := writeSixelFixture(t, t.TempDir(), 20, 4)
	origin := showFixture(t, term, f, "IMGTOP")
	if hv := replayHost(t, host.bytes(), 120, 40); hv.sixels == 0 {
		t.Fatalf("the host was sent no sixel image")
	}

	switchAwayAndBack(t, base, term, "IMGTOP")
	waitUntil(t, "the host shows the sixel image again after the switch back", uiTimeout, func() (bool, string) {
		hv := replayHost(t, host.bytes(), 120, 40)
		return countHostImageCells(hv) >= f.cols*f.rows, fmt.Sprintf("%d image cells on the host", countHostImageCells(hv))
	})
	pause(t, "the frames after the first one can still move or crop the picture, and the last one is what the host shows", time.Second)
	saveFrame(t, term, "sixel-back")
	hv := replayHost(t, host.bytes(), 120, 40)
	checkHostImage(t, "after the switch back", term, hv, f, origin)
}

// TestPlaceholderImageComesBackAfterASessionSwitch: an image drawn with
// placeholder cells, as yazi and kitten icat --unicode-placeholder draw one,
// is placed again at its first cell after a session switch. On a host that
// draws placeholders and on one that does not (#2632), since the snapshot
// holds no placeholder cells for either.
func TestPlaceholderImageComesBackAfterASessionSwitch(t *testing.T) {
	for _, placeholders := range []bool{true, false} {
		t.Run(map[bool]string{true: "host-placeholders", false: "no-host-placeholders"}[placeholders], func(t *testing.T) {
			base := newMainAndOther(t)
			env := []string{"TUIOS_SIXEL_GRAPHICS=0"}
			if placeholders {
				env = append(env, "TUIOS_KITTY_PLACEHOLDERS=1")
			}
			host := newKittyHost()
			term := attachIn(t, base, "main", startOpts{cols: 120, rows: 40, out: host, env: env})
			host.answerProbe(t, term)
			clientShows(t, base, "main")
			enterTerminalMode(t, term)
			runToExit(t, term, "clear; printf '"+icatStylePlaceholders("AF''TER")+"'")
			x, y, ok := screenMark(term.Screen().Text(), "AFTER")
			if !ok {
				t.Fatalf("the fixture's mark is not on the screen\n%s", term.Snapshot())
			}
			// The image is three cells wide, and AFTER follows its first row.
			want := fmt.Sprintf("%d;%d", y+1, x-3+1)

			host.mark("back")
			switchAwayAndBack(t, base, term, "AFTER")
			waitUntil(t, "the host places the image at its first placeholder cell, "+want+", after the switch back", uiTimeout, func() (bool, string) {
				back := sinceMark(host.bytes(), "back")
				return lastPlacedAt(back) == want, graphicsReport(back)
			})
			saveFrame(t, term, "placeholder-back")
		})
	}
}

// countHostImageCells is how many cells of the stand-in sixel host show image
// pixels.
func countHostImageCells(hv *hostView) int {
	n := 0
	for y := range hv.emu.Height() {
		for x := range hv.emu.Width() {
			if c := hv.emu.CellAt(x, y); c != nil {
				if id, _, _, ok := vt.ParseSixelMarker(c.Content); ok && id != 0 {
					n++
				}
			}
		}
	}
	return n
}
