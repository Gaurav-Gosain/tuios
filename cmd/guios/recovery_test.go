package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func TestRecoveryInstructionFits(t *testing.T) {
	const detail = "The daemon socket does not exist.\nCheck TUIOS_SOCKET.\nStart the daemon.\nTry again.\nUse the same socket."
	for _, width := range []int{560, 1160} {
		tt := ui.NewTester(func(c *ui.Context) {
			new(App).message(c, paletteFor(c), "Connection failed", detail, "Retry", func() {})
		}, width, 620)
		for range 3 {
			tt.Frame()
		}
		r, ok := tt.Find(detail)
		if !ok || r.H < 5*fsBody*1.4 || r.X < 0 || r.X+r.W > float32(width) {
			t.Errorf("width %d: detail bounds %+v, text %q", width, r, tt.Texts())
		}
	}
}
