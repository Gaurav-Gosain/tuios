package vt

import (
	"fmt"
	"testing"
)

// TestTrimmedCountsWithNoMarkers: the count of dropped history lines is the
// origin of every stored row, so it must go on in a pane with no shell marks.
func TestTrimmedCountsWithNoMarkers(t *testing.T) {
	e := NewWithScrollback(10, 2, 5)
	for i := range 20 {
		_, _ = fmt.Fprintf(e, "row%d\r\n", i)
	}
	if got := e.SemanticMarkers().Trimmed(); got != 14 {
		t.Fatalf("the pane counts %d dropped lines, want 14", got)
	}
}
