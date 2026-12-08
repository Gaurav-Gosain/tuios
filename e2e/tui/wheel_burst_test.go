package tuie2e

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestWheelBurstDrawsOncePerFrame sends twenty wheel notches in one write, as
// a browser or a trackpad does when it delivers many wheel events in one frame.
// tuios used to compose and write a frame for each notch, so a burst cost a
// full frame per notch. It must now draw a few frames for the burst, and the
// last frame must show where all the notches scrolled to: the same place the
// same notches reach one at a time.
//
// Negative control, recorded in NEGATIVE_CONTROLS.md: without the frame budget
// on the wheel the burst draws one frame per notch, and the frame count fails.
func TestWheelBurstDrawsOncePerFrame(t *testing.T) {
	requireReal(t, "counts frames on the wire")
	frames := &frameCounter{}
	term, _ := start(t, startOpts{out: frames})
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)

	const total = 2000
	fillScrollback(t, term, "BURST", total)
	col, row := paneCell(t, term)

	const notches = 20
	wheelAt(t, term, col, row, tuitest.MouseWheelUp, notches)
	waitScrolledTo(t, term, "BURST", "the wheel did not scroll", func(n int) bool { return n > 0 && n < total })
	slow := settledScroll(t, term, "BURST")
	wheelAt(t, term, col, row, tuitest.MouseWheelDown, notches)
	waitScrolledTo(t, term, "BURST", "the wheel did not scroll back", func(n int) bool { return n == total })
	stayAt(t, term, total, "the view stays at the bottom")
	t.Logf("%d notches one at a time scroll to %d of %d", notches, slow, total)

	sgr, ok := tuitest.MouseEvent{Col: col, Row: row, Button: tuitest.MouseWheelUp, Action: tuitest.MousePress}.EncodeSGR()
	if !ok {
		t.Fatal("the wheel event has no SGR encoding")
	}
	before := frames.count()
	if err := term.SendKeys(strings.Repeat(sgr, notches)); err != nil {
		t.Fatalf("send the wheel burst: %v", err)
	}
	waitScrolledTo(t, term, "BURST", "the last frame of the burst is not where the notches scrolled to",
		func(n int) bool { return n == slow })
	stayAt(t, term, slow, "the burst stays where the notches scrolled to")
	drawn := frames.count() - before
	t.Logf("a burst of %d wheel notches drew %d frames", notches, drawn)
	if drawn > notches/4 {
		t.Fatalf("a burst of %d wheel notches drew %d frames; want about one a frame period, not one a notch",
			notches, drawn)
	}
	alive(t, term, "after a wheel burst")
}

func stayAt(t *testing.T, term *tuitest.Terminal, line int, what string) {
	t.Helper()
	stayTrue(t, what, scrollSettleQuiet, func() (bool, string) {
		n := newestVisible(term.Screen(), "BURST")
		return n == line, "the newest line on screen is BURST-" + strconv.Itoa(n) + "-END"
	})
}
