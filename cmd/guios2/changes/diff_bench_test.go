package changes

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
)

func TestBenchBigDiffScroll(t *testing.T) {
	const lines = 2450
	var oldBuf, newBuf strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&oldBuf, "func g%d(x int) int { return x*%d + len(\"line %d\") } // original %d\n", i, i, i, i)
		fmt.Fprintf(&newBuf, "func g%d(x int) int { return (x+3)*%d + len(\"line %d\") } // edited %d\n", i, i, i, i)
	}
	rev := NewEditReview(integration.EditBody{
		Tool: "Edit",
		Path: "mid.go",
		Hunks: []integration.EditHunk{
			{Old: oldBuf.String(), New: newBuf.String()},
		},
	}, "JetBrainsMono Nerd Font Mono", 12)
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
			rev.View()
		})
	}, 900, 700, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	for range 4 {
		tt.Frame()
	}

	const frames = 20
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	t0 := time.Now()
	for range frames {
		tt.Scroll(ui.Point{X: 450, Y: 400}, 0, 60)
		tt.Frame()
	}
	dur := time.Since(t0)
	runtime.ReadMemStats(&after)
	perKB := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / frames
	perMs := float64(dur.Microseconds()) / 1000.0 / frames
	t.Logf("guios2_diff_4900: %.2f ms/frame, %.1f KB allocated per scrolled frame", perMs, perKB)
	if perKB > 4096 {
		t.Fatalf("scrolled frame of 4,900-line diff allocated %.1f KB, over 4096 KB budget", perKB)
	}
}
