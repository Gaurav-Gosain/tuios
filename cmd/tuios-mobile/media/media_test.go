package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPreparePicture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	var source bytes.Buffer
	if err := jpeg.Encode(&source, image.NewRGBA(image.Rect(0, 0, 3200, 800)), nil); err != nil {
		t.Fatal(err)
	}
	photo := append([]byte{255, 216, 255, 225, 0, 12}, []byte("Exif\x00\x00GPS!")...)
	photo = append(photo, source.Bytes()[2:]...)
	if err := os.WriteFile(path, photo, 0600); err != nil {
		t.Fatal(err)
	}
	data, err := prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 1600 || cfg.Height != 400 || len(data) > maxBytes || bytes.Contains(data, []byte("GPS!")) {
		t.Fatalf("%v, %v", cfg, err)
	}
}

func TestKeepScreenshotPixels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "screen.png")
	var source bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 80, 160))
	img.Set(12, 43, color.NRGBA{20, 48, 111, 255})
	if err := png.Encode(&source, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, source.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(data))
	if err != nil || got.At(12, 43) != img.At(12, 43) {
		t.Fatal("screenshot changed", err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(path); err == nil {
		t.Fatal("accepted unreadable file")
	}
}
