package tuie2e

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestWheelBurstDrawsOncePerFrame sends twenty wheel notches in one write, as
// a browser or a trackpad does when it delivers many wheel events in one frame.
// tuios used to compose and write a frame for each notch, so a burst cost a
// full frame per notch. It must now draw a few frames for the burst, and the
// burst must do all that the same notches do one at a time: scroll as far in a
// pane and in copy mode, and send every report to a pane that asked for the
// mouse, as less or vim do. Each case compares the settled screen after the
// burst with the settled screen after twenty single notches.
//
// Negative control, recorded in NEGATIVE_CONTROLS.md: without the frame budget
// on the wheel the burst draws one frame per notch, and the frame count fails.
func TestWheelBurstDrawsOncePerFrame(t *testing.T) {
	requireReal(t, "counts frames on the wire")
	cases := []struct {
		name   string
		mouse  bool
		copy   bool
		frames bool
	}{
		{name: "pane", frames: true},
		{name: "copy mode", copy: true, frames: true},
		{name: "pane with mouse reporting", mouse: true},
		{name: "copy mode with mouse reporting", mouse: true, copy: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			frames := &frameCounter{}
			term, _ := start(t, startOpts{out: frames})
			waitBoot(t, term)
			newWindow(t, term)
			enterTerminalMode(t, term)
			fillScrollback(t, term, "BURST", wheelBurstLines)
			col, row := paneCell(t, term)
			const notches = 20

			arm := func() {
				if tc.mouse {
					runInShell(t, term, `printf '\033[?1000h\033[?1006h'; : > wheel.log; echo ARM""ED; stty -echo -icanon min 1; dd bs=1 of=wheel.log 2>/dev/null`,
						"ARMED", shellTimeout)
				}
				if tc.copy {
					sendKeys(t, term, tuitest.Ctrl('b'), "[")
					waitUntil(t, "ctrl+b [ did not open copy mode", uiTimeout, func() (bool, string) {
						return strings.Contains(term.Screen().Text(), "y yank"), term.Snapshot()
					})
				}
			}
			disarm := func(seen wheelSeen) wheelSeen {
				switch {
				case tc.copy:
					sendKeys(t, term, "q")
					waitUntil(t, "q did not leave copy mode", uiTimeout, func() (bool, string) {
						return !strings.Contains(term.Screen().Text(), "y yank"), term.Snapshot()
					})
				case !tc.mouse:
					wheelAt(t, term, col, row, tuitest.MouseWheelDown, notches)
				}
				if tc.mouse {
					sendKeys(t, term, tuitest.Ctrl('c'))
					runInShell(t, term, `stty sane; printf '\033[?1000l'; echo WHEELS $(tr -cd M < wheel.log | wc -c) COUNT""ED`,
						"COUNTED", shellTimeout)
					all := wheelCount.FindAllStringSubmatch(term.Screen().Text(), -1)
					if len(all) == 0 {
						t.Fatalf("no wheel count on screen\n%s", term.Snapshot())
					}
					seen.reports, _ = strconv.Atoi(all[len(all)-1][1])
				} else {
					waitScrolledTo(t, term, "BURST", "the view did not come back to the bottom",
						func(n int) bool { return n == wheelBurstLines })
				}
				return seen
			}
			moved := func(start wheelSeen) {
				if !tc.mouse {
					waitUntil(t, "the wheel did not scroll", uiTimeout, func() (bool, string) {
						w := wheelState(term)
						return w != start, w.String()
					})
				}
			}

			arm()
			start := settledWheel(t, term)
			wheelAt(t, term, col, row, tuitest.MouseWheelUp, notches)
			moved(start)
			slow := disarm(settledWheel(t, term).from(start))
			t.Logf("%d notches one at a time: %s", notches, slow)

			arm()
			start = settledWheel(t, term)
			sgr, ok := tuitest.MouseEvent{Col: col, Row: row, Button: tuitest.MouseWheelUp, Action: tuitest.MousePress}.EncodeSGR()
			if !ok {
				t.Fatal("the wheel event has no SGR encoding")
			}
			before := frames.count()
			if err := term.SendKeys(strings.Repeat(sgr, notches)); err != nil {
				t.Fatalf("send the wheel burst: %v", err)
			}
			moved(start)
			if !tc.mouse {
				waitUntil(t, "the burst did not scroll as far as the same notches one at a time", uiTimeout, func() (bool, string) {
					w := wheelState(term).from(start)
					return w == slow, "burst " + w.String() + ", one at a time " + slow.String()
				})
			}
			burst := settledWheel(t, term).from(start)
			drawn := frames.count() - before
			t.Logf("a burst of %d wheel notches drew %d frames", notches, drawn)
			if tc.frames && drawn > notches/4 {
				t.Fatalf("a burst of %d wheel notches drew %d frames; want about one a frame period, not one a notch",
					notches, drawn)
			}
			burst = disarm(burst)
			t.Logf("a burst of %d wheel notches: %s", notches, burst)
			if burst != slow || slow == (wheelSeen{}) {
				t.Fatalf("a burst of %d wheel notches: %s; %d notches one at a time: %s", notches, burst, notches, slow)
			}
			alive(t, term, "after a wheel burst")
		})
	}
}

const wheelBurstLines = 2000

var wheelCount = regexp.MustCompile(`WHEELS (\d+) COUNTED`)

type wheelSeen struct{ lines, reports int }

func (w wheelSeen) from(start wheelSeen) wheelSeen {
	return wheelSeen{lines: start.lines - w.lines, reports: w.reports}
}

func (w wheelSeen) String() string {
	return "scrolled " + strconv.Itoa(w.lines) + " lines, " + strconv.Itoa(w.reports) + " wheel reports in the pane"
}

func wheelState(term *tuitest.Terminal) wheelSeen {
	return wheelSeen{lines: newestVisible(term.Screen(), "BURST")}
}

func settledWheel(t *testing.T, term *tuitest.Terminal) wheelSeen {
	t.Helper()
	last := wheelState(term)
	steady := time.Now()
	waitUntil(t, "the screen did not settle", scrollSettleCap, func() (bool, string) {
		if w := wheelState(term); w != last {
			last, steady = w, time.Now()
		}
		return time.Since(steady) >= scrollSettleQuiet, last.String()
	})
	return last
}
