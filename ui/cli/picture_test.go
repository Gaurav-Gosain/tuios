package cli

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestSmallPictureTurnsAPhoto(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 320))
	for y := range 320 {
		for x := range 640 {
			c := color.RGBA{B: 255, A: 255}
			if x < 320 {
				c = color.RGBA{R: 255, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")
	for turn, redAt := range map[int]image.Point{1: {0, 0}, 3: {159, 0}, 6: {0, 0}, 8: {0, 119}} {
		exif[6+18+1] = byte(turn)
		app := append([]byte{0xff, 0xe1, 0, 0}, exif...)
		binary.BigEndian.PutUint16(app[2:], uint16(len(exif)+2))
		raw := append(append([]byte{0xff, 0xd8}, app...), b.Bytes()[2:]...)
		small, err := smallPicture(raw)
		if err != nil {
			t.Fatal(err)
		}
		out, err := png.Decode(bytes.NewReader(small))
		if err != nil {
			t.Fatal(err)
		}
		want := image.Pt(160, 80)
		if turn >= 5 {
			want = image.Pt(60, 120)
		}
		if out.Bounds().Size() != want {
			t.Errorf("turn %d: %v, want %v", turn, out.Bounds().Size(), want)
			continue
		}
		if r, _, bl, _ := out.At(redAt.X, redAt.Y).RGBA(); r < bl {
			t.Errorf("turn %d: the red half is not at %v", turn, redAt)
		}
	}
}

func FuzzSmallPicture(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00II*\x00\x08\x00\x00\x00"))
	f.Add([]byte("nope"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if c, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil && c.Width*c.Height > 1<<20 {
			return
		}
		turnOf(raw)
		_, _ = smallPicture(raw)
	})
}
