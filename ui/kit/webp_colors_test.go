package kit

import (
	"image/color"
	"os"
	"testing"
)

// The center sample is Y=50, Cb=137, Cr=127 in the limited range of VP8.
func TestStillWebPColors(t *testing.T) {
	raw, err := os.ReadFile("../examples/gallery/app/media/mark.webp")
	if err != nil {
		t.Fatal(err)
	}
	clip, err := decodeClip(raw)
	if err != nil {
		t.Fatal(err)
	}
	img := clip.frames[0]
	c := color.NRGBAModel.Convert(img.At(64, 64)).(color.NRGBA)
	if c != (color.NRGBA{R: 38, G: 37, B: 58, A: 255}) {
		t.Errorf("center pixel %v, want 38 37 58 255", c)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Error("lost transparency")
	}
}
