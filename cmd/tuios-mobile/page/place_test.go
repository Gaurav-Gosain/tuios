package page

import (
	"bytes"
	"context"
	im "image"
	"image/color"
	"image/draw"
	"image/png"
	"runtime"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestDocumentPicturesKeepTheirPlace(t *testing.T) {
	var data bytes.Buffer
	sample := im.NewRGBA(im.Rect(0, 0, 520, 200))
	draw.Draw(sample, sample.Bounds(), im.NewUniform(color.RGBA{R: 241, G: 55, B: 85, A: 255}), im.Point{}, draw.Src)
	if err := png.Encode(&data, sample); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	doc := Markdown("![status](badge.png) ![tests](tests.png)\n\n![Banner](banner.png)\n\nRead this line.")
	tt := ui.NewTester(func() {
		View(doc, &Options{Size: 16, Load: func(ctx context.Context, from string) ([]byte, error) {
			select {
			case <-gate:
				return data.Bytes(), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}})
	}, 460, 700)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	line := func() float32 {
		b, ok := tt.Find("Read this line.")
		if !ok {
			t.Fatal("missing line")
		}
		return b.Y
	}
	y := line()
	close(gate)
	for end := time.Now().Add(5 * time.Second); ; {
		runtime.Gosched()
		tt.Frame()
		if got := line(); got != y {
			t.Fatalf("the line moved from %v to %v", y, got)
		}
		if bytes.Contains(tt.Image().Pix, []byte{241, 55, 85, 255}) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("pictures did not load: %q", tt.Texts())
		}
	}
}
