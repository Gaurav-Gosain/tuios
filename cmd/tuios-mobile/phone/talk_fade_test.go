package phone

import (
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestToolEdgesShowHiddenText(t *testing.T) {
	for _, width := range []float32{200, 600} {
		r := ui.NewTester(func() {
			column(s.Width(200), s.Background(s.RGB(0, 0, 0))).Children(func() {
				wideText(func() {
					ui.Box().Style(s.Width(width), s.Height(30), s.Background(s.RGB(255, 255, 255)))
				})
			})
		}, 200, 70)
		check := func(left, right bool) {
			t.Helper()
			r.Advance(time.Second)
			img := r.Image()
			for _, e := range []struct {
				x, dir int
				fades  bool
			}{{1, 1, left}, {198, -1, right}} {
				edge := img.RGBAAt(e.x, 20).R
				middle := img.RGBAAt(e.x+8*e.dir, 20).R
				inside := img.RGBAAt(e.x+24*e.dir, 20).R
				if inside < 250 || e.fades && (edge > 50 || middle <= edge || middle >= inside) || !e.fades && edge < 250 {
					t.Errorf("width %g at x=%d, fade %v, brightness %d, %d, %d", width, e.x, e.fades, edge, middle, inside)
				}
			}
		}
		check(false, width > 200)
		if width > 200 {
			r.Scroll(ui.Point{X: 100, Y: 20}, 100, 0)
			check(true, true)
			r.Scroll(ui.Point{X: 100, Y: 20}, 600, 0)
			check(true, false)
		}
		r.Close()
	}
}
