package main

import "testing"

// TestScreenHasOneHold: the app never holds the screen twice, and lets it go.
func TestScreenHasOneHold(t *testing.T) {
	held, made := 0, 0
	keep := oneHold(func() func() { held++; made++; return func() { held-- } })
	for i, on := range []bool{false, true, true, false, false, true} {
		keep(on)
		if want := map[bool]int{true: 1}[on]; held != want {
			t.Fatalf("step %d: %d holds, not %d", i, held, want)
		}
	}
	if made != 2 {
		t.Fatalf("%d holds in all", made)
	}
}
