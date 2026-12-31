package app

import "testing"

func TestDialogResizeDropsWholeClusters(t *testing.T) {
	if got := fieldTail("e\u0301x", 1); got != "x" {
		t.Errorf("orphan accent in %q", got)
	}
	if got := fieldTail("e\u0301x", 2); got != "e\u0301x" {
		t.Errorf("lost accent in %q", got)
	}
}
