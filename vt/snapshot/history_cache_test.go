package snapshot

import (
	"reflect"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// A cold save must not allocate a second copy of each row in the grid.
// AllocsPerRun calls the function once to warm up and once to measure.
func TestCaptureHistoryLeavesGridCold(t *testing.T) {
	const height = 60
	panes := []*vt.Emulator{vt.NewEmulator(190, height), vt.NewEmulator(190, height)}
	for _, e := range panes {
		_, _ = e.WriteString(strings.Repeat("x", 190*height))
	}
	i := 0
	cold := testing.AllocsPerRun(1, func() {
		CaptureHistory(panes[i], 0)
		i++
	})
	warm := testing.AllocsPerRun(1, func() {
		CaptureHistory(panes[0], 0)
	})
	if cold-warm >= height/2 {
		t.Fatalf("The first save made %.0f extra allocations for %d rows.", cold-warm, height)
	}
}

func TestCaptureHistoryMatchesCellReads(t *testing.T) {
	e := vt.NewEmulator(20, 5)
	_, _ = e.WriteString("one\r\n\x1b[31m界 text\x1b[0m")
	for _, switchScreen := range []string{"", "\x1b[?1049hother"} {
		_, _ = e.WriteString(switchScreen)
		got := CaptureHistory(e, 0)
		want := CaptureHistory(struct{ vt.Terminal }{e}, 0)
		if !reflect.DeepEqual(got.screen, want.screen) {
			t.Fatalf("The saved rows differ from the main screen. Alternate screen active: %t", e.IsAltScreen())
		}
	}
}
