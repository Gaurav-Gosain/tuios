package theme

import (
	"testing"
	"time"
)

func TestMotionDuration(t *testing.T) {
	for _, d := range []time.Duration{MotionFast, MotionBase, MotionPage} {
		if d != time.Second/8 {
			t.Fatalf("transition lasted %v", d)
		}
	}
}
