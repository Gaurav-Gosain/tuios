package app

import (
	"testing"

	"tuios.dev/vt"
)

func TestQuickLookSearchKeepsMarkerText(t *testing.T) {
	marker := vt.SixelMarker(7, 0, 0)
	preview := newQuickLookCopy([]string{marker, ""}, 1, 1, false)
	for _, q := range []string{marker, " "} {
		hits := 0
		preview.SearchScrollback(0, 1, q, true, func(y, start, end int) bool {
			if y != 0 || start != 0 || end != 1 {
				t.Errorf("The match is at row %d in columns [%d, %d).", y, start, end)
			}
			hits++
			return true
		})
		if (q == marker && hits != 1) || (q == " " && hits != 0) {
			t.Errorf("The search for %q found %d matches.", q, hits)
		}
	}
}
