package tuie2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const homeEndLine = "HOME-start middle END-tail"

const homeEndCmd = `clear; printf 'HOME%sstart middle END%stail\n' - -`

func copyCursorMoved(t *testing.T, term *tuitest.Terminal, row, from int, what string) int {
	t.Helper()
	var col int
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r, c, ok := copyCursorCell(s)
		col = c
		return ok && r == row && c != from
	}, uiTimeout); err != nil {
		t.Fatalf("%s: the copy cursor did not move off column %d on row %d\n%s", what, from, row, term.Snapshot())
	}
	return col
}

func toMiddle(t *testing.T, term *tuitest.Terminal, row int) int {
	t.Helper()
	line := term.Screen().Line(row)
	before, _, ok := strings.Cut(line, "middle")
	if !ok {
		t.Fatalf("row %d does not hold the line: %q", row, line)
	}
	col := len([]rune(before))
	if err := term.SendKeys("?middle", tuitest.Enter); err != nil {
		t.Fatalf("search: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r, c, ok := copyCursorCell(s)
		return ok && r == row && c == col
	}, uiTimeout); err != nil {
		t.Fatalf("the search did not land on row %d column %d\n%s", row, col, term.Snapshot())
	}
	return col
}

const indentLine = "    INDENT-text rest"

func screenCol(t *testing.T, term *tuitest.Terminal, row int, needle string, off int) int {
	t.Helper()
	line := term.Screen().Line(row)
	before, _, ok := strings.Cut(line, needle)
	if !ok {
		t.Fatalf("row %d does not hold %q: %q", row, needle, line)
	}
	return len([]rune(before)) + off
}

func TestCopyModeHomeAndEnd(t *testing.T) {
	term, out := startWhitespaceClient(t, false)
	runInShell(t, term, "clear; printf '%s\\n' '"+indentLine+"'; "+strings.TrimPrefix(homeEndCmd, "clear; "), "END-tail", shellTimeout)
	settled(t, term, "the pane draws the output", 300*time.Millisecond)
	row := lastRowWith(term.Screen(), homeEndLine)
	if row < 0 {
		t.Fatalf("the line is not on the screen\n%s", term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Ctrl('b'), "["); err != nil {
		t.Fatalf("send prefix+[: %v", err)
	}
	waitCopyCursor(t, term, "prefix+[")

	mid := toMiddle(t, term, row)
	sendEach(t, term, "0")
	zero := copyCursorMoved(t, term, row, mid, "0")
	mid = toMiddle(t, term, row)
	sendEach(t, term, "$")
	dollar := copyCursorMoved(t, term, row, mid, "$")
	if want := screenCol(t, term, row, homeEndLine, len(homeEndLine)-1); dollar != want {
		t.Fatalf("$ put the copy cursor on column %d, want column %d, the last l of END-tail", dollar, want)
	}

	mid = toMiddle(t, term, row)
	sendEach(t, term, tuitest.Home)
	if got := copyCursorMoved(t, term, row, mid, "Home"); got != zero {
		t.Fatalf("Home put the copy cursor on column %d, want column %d where 0 puts it", got, zero)
	}
	mid = toMiddle(t, term, row)
	sendEach(t, term, tuitest.End)
	if got := copyCursorMoved(t, term, row, mid, "End"); got != dollar {
		t.Fatalf("End put the copy cursor on column %d, want column %d where $ puts it", got, dollar)
	}

	toMiddle(t, term, row)
	from := len(clipboardWrites(out))
	sendEach(t, term, "v", tuitest.Home, "y")
	if got, want := rawWrite(t, term, out, from, "v Home y"), "HOME-start m"; got != want {
		t.Fatalf("v Home y copied %q, want %q", got, want)
	}
	toMiddle(t, term, row)
	from = len(clipboardWrites(out))
	sendEach(t, term, "v", tuitest.End, "y")
	if got, want := rawWrite(t, term, out, from, "v End y"), "middle END-tail"; got != want {
		t.Fatalf("v End y copied %q, want %q", got, want)
	}

	irow := lastRowWith(term.Screen(), indentLine)
	if irow < 0 {
		t.Fatalf("the indented line is not on the screen\n%s", term.Snapshot())
	}
	rest := screenCol(t, term, irow, "rest", 0)
	if err := term.SendKeys("?rest", tuitest.Enter); err != nil {
		t.Fatalf("search: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r, c, ok := copyCursorCell(s)
		return ok && r == irow && c == rest
	}, uiTimeout); err != nil {
		t.Fatalf("the search did not land on row %d column %d\n%s", irow, rest, term.Snapshot())
	}
	sendEach(t, term, "^")
	if got, want := copyCursorMoved(t, term, irow, rest, "^"), screenCol(t, term, irow, "INDENT", 0); got != want {
		t.Fatalf("^ put the copy cursor on column %d, want column %d, the I of INDENT", got, want)
	}
	alive(t, term, "after Home and End in copy mode")
}

// TestCopyModeEndRebinds moves the line end action from End to ctrl+e.
func TestCopyModeEndRebinds(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, copyCursorConfig+"\n[keybindings.copy_mode]\ncopy_mode_line_end = [\"ctrl+e\"]\n")
	term := startIn(t, base, copyColorOpts)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, homeEndCmd, "END-tail", shellTimeout)
	time.Sleep(300 * time.Millisecond)
	row := lastRowWith(term.Screen(), homeEndLine)
	if err := term.SendKeys(tuitest.Ctrl('b'), "["); err != nil {
		t.Fatalf("send prefix+[: %v", err)
	}
	waitCopyCursor(t, term, "prefix+[")

	mid := toMiddle(t, term, row)
	sendEach(t, term, "$")
	dollar := copyCursorMoved(t, term, row, mid, "$")

	mid = toMiddle(t, term, row)
	sendEach(t, term, tuitest.End)
	time.Sleep(500 * time.Millisecond)
	if r, c, ok := copyCursorCell(term.Screen()); !ok || r != row || c != mid {
		t.Fatalf("End moved the copy cursor to row %d column %d after it was unbound, want it on column %d\n%s", r, c, mid, term.Snapshot())
	}
	sendEach(t, term, tuitest.Ctrl('e'))
	if got := copyCursorMoved(t, term, row, mid, "ctrl+e"); got != dollar {
		t.Fatalf("ctrl+e put the copy cursor on column %d, want column %d where $ puts it", got, dollar)
	}
	alive(t, term, "after the rebound line end")
}

func paneRowWith(sc tuitest.Screen, text string) int {
	_, rows := sc.Size()
	for r := rows - 1; r >= 0; r-- {
		if line := sc.Line(r); strings.Contains(line, text) && !strings.Contains(line, "?") {
			return r
		}
	}
	return -1
}

// o in a v or V selection moves the copy cursor to the other end (#1226), as
// other-end does in tmux and o in vim. / and ? in a selection move its end to
// the match, and n and N move it on (#2302).
//
// How these could pass wrongly, written down first:
//   - o could do nothing and the copy still match. The issue's case, 0 v l l
//     o l, copies "bc" only when l moves the start. Without o it copies "abcd".
//   - o could move the cursor and change the selection with it. 0 v l l o y
//     must still copy "abc".
//   - o could swap once and then stick. o o l must move the far end again and
//     copy "abcd".
//   - The other end could be off screen and the cursor left there unseen. The
//     V case moves 45 lines down from a line at the top of the pane, so the
//     start scrolls out, and o must bring its row back with the cursor on it.
func TestCopyModeVisualOtherEnd(t *testing.T) {
	term, out := startWhitespaceClient(t, false)
	runInShell(t, term, `clear; seq -f 'ROW%02g' 1 60; printf 'abc%sdef\n' ''`, "abcdef", shellTimeout)
	time.Sleep(300 * time.Millisecond)
	row := lastRowWith(term.Screen(), "abcdef")
	if row < 0 {
		t.Fatalf("the line is not on the screen\n%s", term.Snapshot())
	}

	toA := func() int {
		t.Helper()
		copySearch(t, term, "abcdef", row)
		sendEach(t, term, "0")
		r, c, ok := copyCursorCell(term.Screen())
		if !ok || r != row {
			t.Fatalf("0 did not keep the copy cursor on row %d\n%s", row, term.Snapshot())
		}
		return c
	}
	cases := []struct {
		keys []any
		want string
	}{
		{[]any{"v", "l", "l", "o", "l", "y"}, "bc"},
		{[]any{"v", "l", "l", "o", "y"}, "abc"},
		{[]any{"v", "l", "l", "o", "o", "l", "y"}, "abcd"},
	}
	for _, tc := range cases {
		toA()
		from := len(clipboardWrites(out))
		sendEach(t, term, tc.keys...)
		what := fmt.Sprint(tc.keys...)
		if got := rawWrite(t, term, out, from, what); got != tc.want {
			t.Fatalf("0 %v copied %q, want %q", tc.keys, got, tc.want)
		}
	}

	a := toA()
	sendEach(t, term, "v", "l", "l", "o")
	if r, c, ok := copyCursorCell(term.Screen()); !ok || r != row || c != a {
		t.Fatalf("0 v l l o put the copy cursor on row %d column %d, want row %d column %d\n%s", r, c, row, a, term.Snapshot())
	}
	copiesFrame(t, term, "other-end-v")
	sendEach(t, term, "q")

	if err := term.SendKeys("?ROW05", tuitest.Enter); err != nil {
		t.Fatalf("search: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r, _, ok := copyCursorCell(s)
		return ok && strings.Contains(s.Line(r), "ROW05")
	}, uiTimeout); err != nil {
		t.Fatalf("the search did not land on ROW05\n%s", term.Snapshot())
	}
	sendEach(t, term, "V", "4", "5", "j")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r, _, ok := copyCursorCell(s)
		return ok && strings.Contains(s.Line(r), "ROW50") && lastRowWith(s, "ROW05") < 0
	}, uiTimeout); err != nil {
		t.Fatalf("V 45j did not reach ROW50 with ROW05 off screen\n%s", term.Snapshot())
	}
	copiesFrame(t, term, "other-end-V-before")
	sendEach(t, term, "o")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r, _, ok := copyCursorCell(s)
		return ok && strings.Contains(s.Line(r), "ROW05")
	}, uiTimeout); err != nil {
		t.Fatalf("o did not bring the copy cursor to ROW05 on screen\n%s", term.Snapshot())
	}
	copiesFrame(t, term, "other-end-V-after")
	from := len(clipboardWrites(out))
	sendEach(t, term, "j", "y")
	var want []string
	for i := 6; i <= 50; i++ {
		want = append(want, fmt.Sprintf("ROW%02d", i))
	}
	if got := rawWrite(t, term, out, from, "V 45j o j y"); got != strings.Join(want, "\n") {
		t.Fatalf("V 45j o j y copied %q, want ROW06 to ROW50", got)
	}

	toRow := func(name string) {
		t.Helper()
		if err := term.SendKeys(tuitest.Ctrl('b'), "["); err != nil {
			t.Fatalf("send prefix+[: %v", err)
		}
		waitCopyCursor(t, term, "prefix+[")
		if err := term.SendKeys("?"+name, tuitest.Enter); err != nil {
			t.Fatalf("search: %v", err)
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			r, _, ok := copyCursorCell(s)
			return ok && strings.Contains(s.Line(r), name)
		}, uiTimeout); err != nil {
			t.Fatalf("the search did not land on %s\n%s", name, term.Snapshot())
		}
	}
	searches := []struct {
		start string
		keys  []any
		want  string
	}{
		{"ROW05", []any{"V", "/ROW0", tuitest.Enter, "n", "n", "y"}, "ROW05\nROW06\nROW07\nROW08"},
		{"ROW30", []any{"v", "?ROW28", tuitest.Enter, "y"}, "ROW28\nROW29\nR"},
		{"ROW40", []any{"v", "l", "l", "/ROW4", tuitest.Esc, "y"}, "ROW"},
	}
	for i, tc := range searches {
		toRow(tc.start)
		from := len(clipboardWrites(out))
		for _, k := range tc.keys {
			sendEach(t, term, k)
			if i == 0 && k == "/ROW0" {
				if err := term.WaitFor(func(s tuitest.Screen) bool {
					r, _, ok := copyCursorCell(s)
					return ok && strings.Contains(s.Line(r), "ROW06") && paneRowWith(s, "ROW05") >= 0
				}, uiTimeout); err != nil {
					t.Fatalf("the prompt did not move the cursor to ROW06 with ROW05 on screen\n%s", term.Snapshot())
				}
				copiesFrame(t, term, "search-in-selection")
			}
		}
		if got := rawWrite(t, term, out, from, tc.start+" "+fmt.Sprint(tc.keys...)); got != tc.want {
			t.Fatalf("from %s, %q copied %q, want %q", tc.start, tc.keys, got, tc.want)
		}
	}
	alive(t, term, "after o in copy mode")
}
