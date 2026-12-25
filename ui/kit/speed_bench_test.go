package kit

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func speedKitFrame(w, h int) *ui.Frame {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")}).Fit(token.TrueColor)
	f := ui.NewFrame(w, h, th)
	f.Begin(time.Unix(1000, 0))
	return f
}

func samplePhotoJPEG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := range 360 {
		for x := range 640 {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 255 / 640), uint8(y * 255 / 360), uint8((x + y) & 255), 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	return buf.Bytes()
}

// BenchmarkImageDrawWarm measures drawing a warm cached Image in cell mode.
func BenchmarkImageDrawWarm(b *testing.B) {
	f := speedKitFrame(200, 50)
	im := &Image{Data: samplePhotoJPEG(), Caption: "Photo"}
	r := cell.Rect{X: 2, Y: 2, W: 60, H: 16}
	im.Draw(f, r)
	b.ReportAllocs()
	for b.Loop() {
		im.Draw(f, r)
	}
}

// BenchmarkImageDrawAfterTabReset measures drawing an Image after Buffer.Tab.Reset.
func BenchmarkImageDrawAfterTabReset(b *testing.B) {
	f := speedKitFrame(200, 50)
	im := &Image{Data: samplePhotoJPEG(), Caption: "Photo"}
	r := cell.Rect{X: 2, Y: 2, W: 60, H: 16}
	im.Draw(f, r)
	b.ReportAllocs()
	for b.Loop() {
		f.Buf.Tab.Reset()
		im.Draw(f, r)
	}
}

// BenchmarkCodeDraw measures drawing a syntax-highlighted Code block.
func BenchmarkCodeDraw(b *testing.B) {
	f := speedKitFrame(200, 50)
	c := &Code{
		File:        "wake.go",
		LineNumbers: true,
		Source:      "package wake\n\nimport \"time\"\n\nfunc Idle(n int, d time.Duration) bool {\n\tif d <= 0 {\n\t\treturn n == 0\n\t}\n\tperMinute := float64(n) / d.Minutes()\n\treturn perMinute < 1\n}\n",
	}
	r := cell.Rect{X: 2, Y: 2, W: 60, H: 14}
	c.Draw(f, r)
	b.ReportAllocs()
	for b.Loop() {
		c.Draw(f, r)
	}
}

// BenchmarkQRDraw measures drawing a QR code.
func BenchmarkQRDraw(b *testing.B) {
	f := speedKitFrame(200, 50)
	q := &QR{Text: "https://tuios.dev"}
	r := cell.Rect{X: 2, Y: 2, W: 60, H: 17}
	q.Draw(f, r)
	b.ReportAllocs()
	for b.Loop() {
		q.Draw(f, r)
	}
}
