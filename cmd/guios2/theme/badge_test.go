package theme

import (
	"image"
	"math"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func inkBounds(img *image.RGBA, rect image.Rectangle, bg [3]uint8) (minY, maxY int, ok bool) {
	minY, maxY = rect.Max.Y, rect.Min.Y-1
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			o := img.PixOffset(x, y)
			dr := int(img.Pix[o]) - int(bg[0])
			dg := int(img.Pix[o+1]) - int(bg[1])
			db := int(img.Pix[o+2]) - int(bg[2])
			if dr < 0 {
				dr = -dr
			}
			if dg < 0 {
				dg = -dg
			}
			if db < 0 {
				db = -db
			}
			if max(dr, max(dg, db)) > 25 {
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
				ok = true
			}
		}
	}
	return minY, maxY, ok
}

func TestCountBadgeDigitInkCenteredAtAllScales(t *testing.T) {
	scales := []float32{1, 1.5, 2}
	labels := []string{"1", "3", "12"}
	for _, sc := range scales {
		for _, lbl := range labels {
			var box ui.Element
			tt := ui.NewTesterWith(func() {
				Apply()
				ui.Current().Root().Style(s.Background(Base), s.Align(s.Center), s.Justify(s.Center))
				box = CountBadge(lbl, NeedSoft, Need)
			}, 120, 80, ui.TesterOptions{Dark: true})
			tt.SetScale(sc)
			tt.Frame()
			b := box.Bounds()
			img := tt.Image()
			x0 := int(math.Round(float64(b.X * sc)))
			y0 := int(math.Round(float64(b.Y * sc)))
			x1 := int(math.Round(float64((b.X + b.W) * sc)))
			y1 := int(math.Round(float64((b.Y + b.H) * sc)))
			bgOff := img.PixOffset(x0+2, y0+2)
			bg := [3]uint8{img.Pix[bgOff], img.Pix[bgOff+1], img.Pix[bgOff+2]}
			minY, maxY, ok := inkBounds(img, image.Rect(x0+2, y0+2, x1-2, y1-2), bg)
			tt.Close()
			if !ok {
				t.Fatalf("scale=%.1f label=%q: no ink pixels found", sc, lbl)
			}
			boxMid := float64(y0+y1-1) / 2.0
			inkMid := float64(minY+maxY) / 2.0
			diffPt := math.Abs(inkMid-boxMid) / float64(sc)
			if diffPt > 1.0 {
				t.Errorf("scale=%.1f label=%q: ink vertical center %.2fpx vs box center %.2fpx (off by %.2f pt > 1.0 pt)",
					sc, lbl, inkMid, boxMid, diffPt)
			}
		}
	}
}
