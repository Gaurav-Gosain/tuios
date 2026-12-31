package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/locate"
)

func TestLocateCountsDistinctRowsAndSignalsOverflow(t *testing.T) {
	seen := make(map[string]bool)
	h := locate.Hit{Path: "a.go", Line: 1}
	if !newLocation(seen, h) {
		t.Fatal("The first location is missing.")
	}
	h.Text = "second message"
	for range locateMaxHits {
		if newLocation(seen, h) {
			t.Fatal("The same location counted twice.")
		}
	}
	for line := 2; line <= locateMaxHits+2; line++ {
		h.Line = line
		want := line <= locateMaxHits
		if newLocation(seen, h) != want {
			t.Fatalf("Incorrect limit at line %d.", line)
		}
	}
	if len(seen) != locateMaxHits+1 {
		t.Fatalf("The command kept %d locations.", len(seen))
	}
}
