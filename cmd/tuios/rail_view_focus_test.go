package main

import "testing"

func TestRailChecksFolderWhenFocusReturns(t *testing.T) {
	r := rexRail{block: "rail"}
	last := ""
	for _, tc := range []struct {
		block string
		check bool
	}{
		{"shell", true}, {"shell", false}, {"rail", false}, {"shell", true}, {"other", true},
	} {
		if got := r.trackFocus(&last, tc.block); got != tc.check {
			t.Errorf("Check the folder of %q. Got %t and expected %t.", tc.block, got, tc.check)
		}
	}
}
