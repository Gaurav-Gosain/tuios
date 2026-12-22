package vt

import "testing"

// TestAnAccentAfterAPromptMarkStaysOffTheNewRow: a prompt mark moves to a new
// row, so a combining accent after it must not redraw the letter there.
func TestAnAccentAfterAPromptMarkStaysOffTheNewRow(t *testing.T) {
	e := NewEmulator(10, 2)
	_, _ = e.Write([]byte("\r\ne\x1b]133;A\x07\xcc\x81"))
	if c := e.CellAt(0, 1); c != nil && c.Content != "" && c.Content != " " {
		t.Fatalf("the new row holds %q", c.Content)
	}
}
