package vt_test

import (
	"slices"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func seqThenRunning(t *testing.T, command string) vt.Terminal {
	t.Helper()
	term := vt.NewWithScrollback(40, 10, 1000)
	writeTerm(t, term, "\x1b]133;A\x07$ \x1b]133;B\x07seq 30\r\n\x1b]133;C\x07"+strings.Repeat("x\r\n", 30)+"\x1b]133;D;0\x07")
	writeTerm(t, term, "\x1b]133;A\x07$ \x1b]133;B\x07"+command+"\r\n\x1b]133;C\x07")
	return term
}

func marksOnScreen(term vt.Terminal) []vt.SemanticMarker {
	return slices.DeleteFunc(term.SemanticMarkers().Markers(), func(m vt.SemanticMarker) bool {
		return m.AbsLine < term.ScrollbackLen()
	})
}

// TestScreenClearKeepsTheRunningCommandMark holds ED 2 to the marks of the
// rows it erases, except the C mark of a command still running: that one
// moves to the top of the cleared screen, where the command's output now
// starts. At a prompt every on-screen mark goes, as before.
func TestScreenClearKeepsTheRunningCommandMark(t *testing.T) {
	term := seqThenRunning(t, "clear")
	if got := len(marksOnScreen(term)); got != 4 {
		t.Fatalf("got %d marks on the screen before the clear, want the D of seq and the A, B and C of clear", got)
	}
	writeTerm(t, term, "\x1b[H\x1b[2J")

	marks := marksOnScreen(term)
	if len(marks) != 1 {
		t.Fatalf("got %d marks on the cleared screen, want the C mark of clear alone: %+v", len(marks), marks)
	}
	if m := marks[0]; m.Type != vt.MarkerCommandExecuted || m.AbsLine != term.ScrollbackLen() || m.Col != 0 || m.CapturedText != "clear" {
		t.Fatalf("mark = %+v, want the running C mark of clear at line %d col 0", m, term.ScrollbackLen())
	}

	writeTerm(t, term, "\x1b]133;D;0\x07\x1b]133;A\x07$ \x1b[H\x1b[2J")
	if marks := marksOnScreen(term); len(marks) != 0 {
		t.Fatalf("a clear at the prompt kept the on-screen marks %+v", marks)
	}
}

// TestAlternateScreenClearLeavesTheMarks holds a full-screen program that
// clears its own screen to that screen: the rows the marks are on are still
// there when it ends.
func TestAlternateScreenClearLeavesTheMarks(t *testing.T) {
	term := seqThenRunning(t, "less")
	before := term.SemanticMarkers().Markers()
	writeTerm(t, term, "\x1b[?1049h\x1b[H\x1b[2Jpage")
	if !term.IsAltScreen() {
		t.Fatal("the alternate screen is not up, so this does not clear it")
	}
	writeTerm(t, term, "\x1b[?1049l")
	if after := term.SemanticMarkers().Markers(); !slices.Equal(after, before) {
		t.Fatalf("marks after the program = %+v, want %+v", after, before)
	}
}

// TestClearScrollbackKeepsTheScreenMarks holds a dropped history to the marks
// in it: the marks of the rows still on the screen stay on those rows.
func TestClearScrollbackKeepsTheScreenMarks(t *testing.T) {
	term := seqThenRunning(t, "make")
	want := marksOnScreen(term)
	for i := range want {
		want[i].AbsLine -= term.ScrollbackLen()
	}
	term.ClearScrollback()
	if got := term.ScrollbackLen(); got != 0 {
		t.Fatalf("%d history lines left after ClearScrollback", got)
	}
	if got := term.SemanticMarkers().Markers(); !slices.Equal(got, want) {
		t.Fatalf("marks after ClearScrollback = %+v, want %+v", got, want)
	}
}
