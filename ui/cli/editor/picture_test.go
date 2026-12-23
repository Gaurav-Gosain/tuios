package editor

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"tuios.dev/ui"
)

func redPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for i := range 800 {
		img.Set(i%40, i/40, color.RGBA{R: 201, G: 12, B: 34, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestChooseAPicture(t *testing.T) {
	photo := redPNG(t)
	asked := ""
	src := idea2(t, "empty")
	e, h := host(t, Options{Source: src,
		List: func(string) (Folder, error) {
			return Folder{Name: "Pictures", Files: []File{{Name: "rows.csv", Path: "/p/rows.csv"}, {Name: "beach.JPG", Path: "/p/beach.JPG"}}}, nil
		},
		Read:    func(string) ([]byte, error) { return nil, nil },
		Picture: func(name string) ([]byte, error) { asked = name; return photo, nil },
		Helper:  &Helper{Name: "Claude", Ask: func(_ context.Context, text string) (string, error) { asked = text; return "No.", nil }},
	}, 150, 47)
	for i, p := range parts {
		if p.name == "Picture" {
			e.addAtEnd(i)
		}
	}
	h.Draw()
	if e.sc.made != 1 {
		t.Errorf("%d samples, want the picture", e.sc.made)
	}
	before := e.Source()
	x, y := at(t, h, "Choose a picture")
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Release, x, y)
	if strings.Contains(h.Text(), "rows.csv") {
		t.Error("the picker shows a file that is not a picture")
	}
	x, y = at(t, h, "beach.JPG")
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Release, x, y)
	if asked != "/p/beach.JPG" || !strings.Contains(string(e.Source()), base64.StdEncoding.EncodeToString(photo)) || strings.Contains(string(e.Source()), "beach") {
		t.Fatalf("asked for %q:\n%s", asked, e.Source())
	}
	valid(t, e.Source())
	h.Draw()
	red := 0
	b := h.Frame.Buf
	for i := range b.Cells {
		if c := b.Tab.StyleOf(b.Cells[i].Style).Fg; c != 0 && c&0xffffff == 0xc90c22 {
			red++
		}
	}
	if red < 100 || e.sc.made != 0 {
		t.Errorf("%d cells show the picture, %d samples", red, e.sc.made)
	}
	made, _, err := share(*e.doc, false)
	if err != nil || strings.Contains(string(made), base64.StdEncoding.EncodeToString(photo)) || !strings.Contains(string(made), "sample-") {
		t.Errorf("the sample copy has the photo: %v", err)
	}
	say(e, h, "anything")
	if strings.Contains(asked, "base64") || !strings.Contains(asked, "kept-0") {
		t.Error("the request carries the photo")
	}
	h.Press("esc")
	h.Press("ctrl+z")
	if !bytes.Equal(e.Source(), before) {
		t.Error("undo does not give the sample back")
	}
}
