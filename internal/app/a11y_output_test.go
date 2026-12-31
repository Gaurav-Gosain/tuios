package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

// TestA11yOutputReadsNewLines: the lines a command prints reach the reader
// once, the prompt line the person typed on does not, and lines that
// scrolled into the history are still read. Negative control: return nil
// from a11yOutput.next.
func TestA11yOutputReadsNewLines(t *testing.T) {
	w := newTestWindow(t, "probe-0001", 40, 6)
	m := newTestOS(w)
	write := func(s string) {
		w.LockIO()
		_, _ = w.Terminal.Write([]byte(s))
		w.UnlockIO()
	}
	write("$ echo hello two")
	if got := m.a11yTree().Output; len(got) != 0 {
		t.Fatalf("the first tree reads %q", got)
	}
	write("\r\nhello two\r\n$ ")
	if got := m.a11yTree().Output; !slices.Equal(got, []string{"hello two"}) {
		t.Fatalf("after the command the tree reads %q", got)
	}
	if got := m.a11yTree().Output; len(got) != 0 {
		t.Fatalf("the next tree reads %q again", got)
	}
	var lines []string
	for i := range 10 {
		lines = append(lines, "line "+string(rune('a'+i)))
	}
	write("seq\r\n" + strings.Join(lines, "\r\n") + "\r\n$ ")
	got := m.a11yTree()
	if !slices.Equal(got.Output, lines) {
		t.Fatalf("after a scroll the tree reads %q", got.Output)
	}
	n, _, _ := got.Find(got.Focus)
	if !strings.HasSuffix(n.Text, "line j\n$ ") || n.Caret != len([]rune(n.Text)) {
		t.Fatalf("pane text %q caret %d", n.Text, n.Caret)
	}
}

func TestA11yCaretCountsRunesBeforeTheCursor(t *testing.T) {
	for _, tc := range []struct {
		input string
		row   string
		caret int
	}{
		{"漢x\x1b[D", "漢x", 1},
		{"e\u0301x\x1b[D", "e\u0301x", 2},
		{"漢  ", "漢  ", 3},
	} {
		w := newTestWindow(t, "caret", 40, 6)
		if _, err := w.Terminal.Write([]byte(tc.input)); err != nil {
			t.Fatal(err)
		}
		text, caret, _ := a11yScreenText(w)
		row, _, _ := strings.Cut(text, "\n")
		if row != tc.row || caret != tc.caret {
			t.Errorf("after %q got row %q and caret %d, want %q and %d", tc.input, row, caret, tc.row, tc.caret)
		}
	}
}

func TestA11yPaneEmptyRead(t *testing.T) {
	w := newTestWindow(t, "empty", 10, 3)
	m := newTestOS(w)
	read := func() a11y.Node {
		tree := a11y.Tree{Focus: "pane:empty", Root: a11y.Node{ID: "pane:empty", Role: a11y.RoleTerminal}}
		m.a11yPaneText(&tree)
		return tree.Root
	}
	w.LockIO()
	busy := read()
	w.UnlockIO()
	empty := read()
	if busy.TextReady || !empty.TextReady || empty.Text != "" || empty.Caret != 0 {
		t.Fatalf("busy ready %t, empty ready %t, text %q, caret %d", busy.TextReady, empty.TextReady, empty.Text, empty.Caret)
	}
}
