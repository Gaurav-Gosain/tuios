package vt

import "testing"

// TestResizeKeepsBlankRowsOutOfTheHistory gives a terminal a listener for
// row moves and makes it smaller. The blank rows under the prompt must go,
// and none of them may reach the history.
func TestResizeKeepsBlankRowsOutOfTheHistory(t *testing.T) {
	term := NewWithScrollback(80, 24, 100)
	defer term.Close()
	remap := func(line int) int { return line }
	term.SetReflowFunc(func(f func(int) int) { remap = f })
	_, _ = term.Write([]byte("one\r\n$ "))
	term.Resize(60, 11)
	if n := term.ScrollbackLen(); n != 0 {
		t.Fatalf("%d blank rows are in the history", n)
	}
	if a, b := remap(0), remap(5); a != 0 || b != 5 {
		t.Fatalf("rows 0 and 5 went to %d and %d", a, b)
	}
}
