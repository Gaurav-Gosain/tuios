package terminal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// The anchor rule, pinned per case. The e2e suite drives the same rule through
// a real pane and a real wheel (e2e/tui/scroll_anchor_test.go); these are the
// fast half, and they are where the clamp's own controls live because no frame
// on screen can tell one end of the clamp from the other.
//
// NEGATIVE CONTROLS, each run by mutating the shipped code and watching the
// named tests fail. Every one of them was run twice, once on the pure emulator
// and once under -tags ghostty, and the two agree:
//
//   - RecordScrollAnchor returning at the top, so nothing is ever anchored:
//     TestAnchorHoldsWhenHistoryIsMergedNotPrinted fails saying the history grew by 300 lines and the offset stayed at 20,
//     TestAClearedHistoryPutsThePaneBackOnLiveOutput fails with an offset of 20
//     against an empty history, and
//     TestOutputBetweenTheTwoHalvesIsNotMistakenForAScroll fails saying the
//     view drifted from line 59 to line 109.
//   - ApplyScrollAnchor returning at the top, so nothing derives an offset:
//     the same three fail. The plain case, new output under a scrolled pane,
//     is held end to end by e2e/tui/scroll_anchor_test.go.
//   - The clamp's lower end (max(..., 0)) removed:
//     TestAClearedHistoryPutsThePaneBackOnLiveOutput fails with an offset of
//     -59, which the render path would read as a row before the start of the
//     ring.
//   - RecordScrollAnchor recording on every call rather than on a changed
//     offset: TestOutputBetweenTheTwoHalvesIsNotMistakenForAScroll fails,
//     because the anchor then follows the end of the history by exactly the
//     amount this whole file exists to cancel.
//   - The clamp's upper end (min(..., sbLen)) removed: NOTHING FAILS, and the
//     control is reported as invalid rather than left looking pinned. An anchor
//     is recorded as top-offset from an offset every caller already
//     clamps to the length, so it is never negative and the upper end is never
//     the binding one. It is kept as defense against a future caller that does
//     not clamp.
//
//   - TestALivePaneIsNotAnchored and TestScrollingBackDownToLiveDropsTheAnchor
//     pass under every control above, which is right: they are about a pane
//     with no anchor to lose, and they are the guard on a fix that held a live
//     pane back from its own output.
//   - TestASaturatedRingKeepsTheOffsetInRange passes under every control above
//     too. It pins a limit rather than the rule, so it is not the row to read
//     for whether the anchor works.

func anchorWindow(t *testing.T, id string) *Window {
	t.Helper()
	w := NewDaemonWindow(id, "pane", 0, 0, 80, 24, 0, "pty-"+id, nil, config.DefaultScrollbackLines)
	if w == nil {
		t.Fatal("NewDaemonWindow returned nil")
	}
	t.Cleanup(w.Close)
	return w
}

func printLines(t *testing.T, w *Window, prefix string, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		w.WriteOutput(fmt.Appendf(nil, "%s-%d\r\n", prefix, i))
	}
}

func scrollBackTo(w *Window, offset int) {
	w.EnterCopyModeImplicit()
	w.CopyMode.ScrollOffset = offset
	w.ScrollbackOffset = offset
	w.RecordScrollAnchor()
}

func TestASaturatedRingKeepsTheOffsetInRange(t *testing.T) {
	w := anchorWindow(t, "anchor-saturated")
	w.SetScrollbackMaxLines(40)
	printLines(t, w, "OLD", 60)

	scrollBackTo(w, 20)
	printLines(t, w, "NEW", 200)
	w.ApplyScrollAnchor()

	sbLen := w.ScrollbackLen()
	if w.ScrollbackOffset < 0 || w.ScrollbackOffset > sbLen {
		t.Fatalf("the offset is %d against a history %d lines long; the render path would "+
			"read a row the ring does not hold", w.ScrollbackOffset, sbLen)
	}
	if w.ScrollbackOffset == 0 {
		t.Fatal("a saturated ring threw the pane back to live output; the user is still " +
			"reading history, however old")
	}
}

// TestOutputBetweenTheTwoHalvesIsNotMistakenForAScroll is why the record half
// acts on a changed offset rather than on every call. Output arrives on a
// background goroutine, so it can land between the derive and the record, and a
// record that took the offset at face value would move the anchor by exactly
// the drift being cancelled.
func TestOutputBetweenTheTwoHalvesIsNotMistakenForAScroll(t *testing.T) {
	w := anchorWindow(t, "anchor-between")
	printLines(t, w, "OLD", 100)

	before := w.ScrollbackLen()
	scrollBackTo(w, 20)

	for range 5 {
		w.ApplyScrollAnchor()
		printLines(t, w, "MID", 10)
		w.RecordScrollAnchor()
	}
	w.ApplyScrollAnchor()

	if got := w.ScrollbackLen() - w.ScrollbackOffset; got != before-20 {
		t.Fatalf("the view drifted from line %d to line %d over five rounds of output "+
			"arriving between the derive and the record", before-20, got)
	}
}

// TestAnchorHoldsWhenHistoryIsMergedNotPrinted is the control on the shape of
// the fix, and it drives the real rehydration path rather than an imitation of
// it: session.TerminalStateOf takes the daemon's snapshot and
// session.ApplyTerminalState merges it into the client's emulator, which is
// what primePaneFromDaemon does on a workspace switch.
//
// The rows it merges never pass through the emulator's scroll path, so a count
// of the lines the emulator scrolled would miss every one of them and the view
// would jump by the whole merge. What is asserted is that the offset grew by
// exactly as much as the history did, which is the same thing said without
// naming an index: the viewport top stayed where it was while the end of the
// history moved away from it.
//
// It asserts that rather than the text of the top row, and the reason is worth
// writing down. On the ghostty backend the merge does not extend the history,
// it replaces it: the client's own oldest lines are dropped and the daemon's
// window becomes the whole of the pane's history, so the content under any
// index moves. That is a defect in ApplyTerminalState's incremental branch
// against that backend, not in the anchor, and the anchor cannot paper over it.
// Filed as issue #146 with the reproduction. Until it is fixed a pane on the
// ghostty backend still jumps on a workspace switch, for that reason and not
// this one.
//
// It also used to push lines into the ring by hand, reading each one back out
// of the emulator to get a line to push. That passed on the pure emulator and
// failed under ghostty, and the backend was right: ScrollbackLine flushes a
// pending restore and PushScrollbackLine buffers into one, so reading between
// pushes tore the restore in half and its hard reset threw the history away.
// Production never interleaves the two, and neither does this now.
func TestAnchorHoldsWhenHistoryIsMergedNotPrinted(t *testing.T) {
	daemon := anchorWindow(t, "anchor-merge-daemon")
	printLines(t, daemon, "OLD", 400)

	w := anchorWindow(t, "anchor-merge")
	printLines(t, w, "OLD", 100)

	before := w.ScrollbackLen()
	scrollBackTo(w, 20)

	state := session.TerminalStateOf(daemon.Terminal, daemon.Terminal.Width(),
		daemon.Terminal.Height(), config.DefaultScrollbackLines, 0)
	session.ApplyTerminalState(w.Terminal, state)
	w.ApplyScrollAnchor()

	grown := w.ScrollbackLen()
	if grown <= before {
		t.Fatalf("the merge left the history at %d lines, up from %d; this test is not "+
			"exercising a history that grew", grown, before)
	}
	if got, want := w.ScrollbackOffset, 20+(grown-before); got != want {
		t.Fatalf("merged history moved the view: the history grew by %d lines and the "+
			"offset went from 20 to %d, want %d. A merge must move the end of the history "+
			"away from the viewport, not drag the viewport along with it.",
			grown-before, got, want)
	}
	if w.CopyMode.ScrollOffset != w.ScrollbackOffset {
		t.Fatalf("copy mode is at offset %d and the render path at %d; the two must agree",
			w.CopyMode.ScrollOffset, w.ScrollbackOffset)
	}
}

// TestAClearedHistoryPutsThePaneBackOnLiveOutput is the lower end of the clamp.
// ED 3 and the alternate screen throw the history away, so there is no line left
// to hold and the offset must not go negative.
func TestAClearedHistoryPutsThePaneBackOnLiveOutput(t *testing.T) {
	w := anchorWindow(t, "anchor-cleared")
	printLines(t, w, "OLD", 100)
	scrollBackTo(w, 20)

	w.ClearScrollback()
	w.ApplyScrollAnchor()

	if w.ScrollbackOffset != 0 {
		t.Fatalf("the offset is %d against an empty history, want 0", w.ScrollbackOffset)
	}
	if _, ok := w.ScrollAnchorLine(); ok {
		t.Fatal("the pane is still anchored with nothing to anchor to")
	}
	if w.InCopyMode() {
		t.Fatal("an implicit copy mode session outlived the scrollback it existed to render")
	}
}

// TestALivePaneIsNotAnchored is the case the idle path depends on: a pane the
// user has not scrolled has no anchor, so neither half does any work and
// nothing holds a live pane back from its own output.
func TestALivePaneIsNotAnchored(t *testing.T) {
	w := anchorWindow(t, "anchor-live")
	printLines(t, w, "OLD", 100)

	w.ApplyScrollAnchor()
	w.RecordScrollAnchor()
	if _, ok := w.ScrollAnchorLine(); ok {
		t.Fatal("a pane nobody scrolled is anchored")
	}

	printLines(t, w, "NEW", 40)
	w.ApplyScrollAnchor()
	if w.ScrollbackOffset != 0 {
		t.Fatalf("a live pane was scrolled back to offset %d by its own output",
			w.ScrollbackOffset)
	}
}

// TestScrollingBackDownToLiveDropsTheAnchor closes the round trip: the user
// scrolling to the bottom is a decision to follow the output again, and the
// anchor must not put them back where they were.
func TestScrollingBackDownToLiveDropsTheAnchor(t *testing.T) {
	w := anchorWindow(t, "anchor-round-trip")
	printLines(t, w, "OLD", 100)
	scrollBackTo(w, 20)

	scrollBackTo(w, 0)
	if _, ok := w.ScrollAnchorLine(); ok {
		t.Fatal("scrolling back down to live output left the pane anchored")
	}

	printLines(t, w, "NEW", 40)
	w.ApplyScrollAnchor()
	if w.ScrollbackOffset != 0 {
		t.Fatalf("the pane was dragged back to offset %d after returning to live output",
			w.ScrollbackOffset)
	}
}

func TestCopyViewAcrossOutput(t *testing.T) {
	for _, reuse := range []bool{true, false} {
		for _, limit := range []int{80, 400} {
			t.Run(fmt.Sprintf("reuse=%t/limit=%d", reuse, limit), func(t *testing.T) {
				makeWindow := func(id string) *Window {
					w := anchorWindow(t, id)
					if _, ok := w.Terminal.ScrollbackBase(); !ok {
						t.Skip("history has no row numbers")
					}
					w.SetScrollbackMaxLines(limit)
					printLines(t, w, "OLD", 150)
					return w
				}
				w := makeWindow("old")
				w.EnterCopyMode()
				w.ScrollbackOffset = 50
				cm := w.CopyMode
				cm.State, cm.ScrollOffset, cm.CursorX, cm.CursorY = CopyModeVisualLine, 50, 1, 5
				cm.VisualStart = Position{Y: w.ScrollbackLen() - 47}
				cm.VisualEnd = Position{X: 6, Y: w.ScrollbackLen() - 45}
				cm.Marks = map[rune]Position{'a': cm.VisualStart}
				w.RecordScrollAnchor()
				top := w.TopRowNumber() - 50
				view := w.CopyView()
				selected := func() string {
					var text strings.Builder
					w.AppendScrollbackSelection(&text, w.CopyMode.VisualStart.Y, 0, w.CopyMode.VisualEnd.Y, 6)
					return text.String()
				}
				want := selected()
				if want == "" {
					t.Fatal("empty selection")
				}
				if !reuse {
					w = makeWindow("rebuilt")
				}
				printLines(t, w, "NEW", 20)
				if !reuse {
					w.EnterCopyMode()
					w.CopyMode.CursorX, w.CopyMode.CursorY = 1, 5
					w.RestoreCopyView(view)
				}
				check := func() {
					t.Helper()
					cm := w.CopyMode
					if w.TopRowNumber()-w.ScrollbackOffset != top || cm.ScrollOffset != w.ScrollbackOffset || cm.CursorX != 1 || cm.CursorY != 5 {
						t.Fatalf("viewport moved to %d, cursor at %d,%d", w.TopRowNumber()-w.ScrollbackOffset, cm.CursorX, cm.CursorY)
					}
					if !cm.State.InVisual() || selected() != want || cm.Marks['a'] != cm.VisualStart {
						t.Fatalf("selection %q, want %q", selected(), want)
					}
				}
				w.ApplyScrollAnchor()
				check()
				printLines(t, w, "MORE", 4)
				w.RLockIO()
				w.HoldScrollAnchorAt(w.ScrollbackLen())
				w.RUnlockIO()
				w.RecordScrollAnchor()
				w.ApplyScrollAnchor()
				check()
				printLines(t, w, "EVICT", limit)
				w.ApplyScrollAnchor()
				if w.ScrollbackOffset != w.ScrollbackLen() || w.HasSelection() {
					t.Fatal("expired selection points at replacement text")
				}
			})
		}
	}
}

func TestCopyViewAtScreen(t *testing.T) {
	w := anchorWindow(t, "at-screen")
	printLines(t, w, "OLD", 60)
	w.EnterCopyMode()
	cm := w.CopyMode
	cm.State = CopyModeVisualChar
	cm.VisualStart = Position{Y: w.ScrollbackLen() + 2}
	cm.VisualEnd = Position{X: 1, Y: w.ScrollbackLen() + 2}
	w.RecordScrollAnchor()
	printLines(t, w, "NEW", 7)
	w.ApplyScrollAnchor()
	if w.ScrollbackOffset != 7 || !w.HasSelection() {
		t.Fatal("selection on screen followed output")
	}
	w.ExitCopyMode()
	w.RecordScrollAnchor()
	printLines(t, w, "NEW", 3)
	w.ApplyScrollAnchor()
	if w.ScrollbackOffset != 0 || w.InCopyMode() {
		t.Fatal("pane did not follow live output")
	}
}

func TestFirstScrollWithBusyWriter(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprintf("cached-%t", cached), func(t *testing.T) {
			w := anchorWindow(t, "busy")
			w.SetScrollbackMaxLines(500)
			printLines(t, w, "OLD", 650)
			if n := w.ScrollbackLenSync(); n != 500 {
				t.Fatalf("history length %d", n)
			}
			if cached {
				w.RowNumbersSync()
			}
			w.LockIO()
			scrollBackTo(w, 3)
			w.ApplyScrollAnchor()
			w.UnlockIO()
			w.ApplyScrollAnchor()
			if w.ScrollbackOffset != 3 || w.CopyMode.ScrollOffset != 3 {
				t.Fatalf("first scroll moved to %d, want 3", w.ScrollbackOffset)
			}
		})
	}
}
