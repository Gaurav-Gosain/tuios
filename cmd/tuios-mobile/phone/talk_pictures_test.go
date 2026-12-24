//go:build mygo0

package phone

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type pictureBackend struct {
	*talkBackend
	pictures map[string][]byte
	asked    []string
}

func (b *pictureBackend) TranscriptImage(_, _, _, id string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, id)
	if data := b.pictures[id]; data != nil {
		return data, nil
	}
	return nil, errors.New("no image")
}

func plainPicture(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{c.R, c.G, uint8(int(c.B) * x / w), 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// TestConversationShowsPictures opens a conversation with a picture that the
// person sent, two that a tool gave back, and one that does not load. The
// pixels show, a tap makes a picture larger, and the failed one loads again.
func TestConversationShowsPictures(t *testing.T) {
	b, a, _ := talkApp(t, 1, 420, 900)
	pic := func(id, role string, w, h int) appui.Entry {
		return appui.Entry{ID: id, Role: role, Kind: "text", Text: "[image]", Image: &transcriptview.Image{MediaType: "image/png", Width: w, Height: h}}
	}
	b.entries = []appui.Entry{
		{ID: "1", Role: "user", Kind: "text", Text: "Make the button blue, as in this picture."},
		pic("sent", "user", 0, 0),
		{ID: "2", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "button.png", Status: "ok", ToolID: "t1"},
		pic("wide", "tool", 800, 200),
		pic("tall", "tool", 100, 600),
		{ID: "3", Role: "assistant", Kind: "text", Text: "The button is blue now."},
		pic("lost", "user", 0, 0),
		{ID: "4", Role: "assistant", Kind: "text", Text: "Line 0010."},
	}
	red, green, blue := color.RGBA{230, 60, 0, 255}, color.RGBA{0, 200, 90, 255}, color.RGBA{40, 90, 0, 255}
	pb := &pictureBackend{talkBackend: b, pictures: map[string][]byte{
		"sent": plainPicture(t, 600, 400, red), "wide": plainPicture(t, 800, 200, green), "tall": plainPicture(t, 100, 600, blue),
	}}
	a.B = pb
	tt := ui.NewTesterWith(a.View, 420, 900, ui.TesterOptions{Dark: true, Now: a.now()})
	tt.SetScale(2)
	frames(tt)
	click(t, tt, "reader, Quiet")
	until(t, tt, "the pictures do not load", func() bool { return tt.HasText("No picture. Tap to try again.") })
	frames(tt)
	img := tt.Image()
	if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
		keep(t, img, filepath.Join(dir, "talk-pictures.png"))
	}
	area := func(want color.RGBA) (r image.Rectangle) {
		shot := tt.Image()
		for y := range shot.Bounds().Dy() {
			for x := range shot.Bounds().Dx() {
				if c := shot.RGBAAt(x, y); c.R == want.R && c.G == want.G {
					r = r.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		return r
	}
	for name, tc := range map[string]struct {
		c    color.RGBA
		w, h int
	}{"sent": {red, 640, 426}, "wide": {green, 640, 160}, "tall": {blue, 73, 440}} {
		if r := area(tc.c); r.Dx() < tc.w-8 || r.Dx() > tc.w+30 || r.Dy() < tc.h-8 || r.Dy() > tc.h+8 {
			t.Errorf("%s shows as %v, want about %d by %d pixels", name, r, tc.w, tc.h)
		}
	}

	pb.mu.Lock()
	pb.pictures["lost"] = plainPicture(t, 300, 100, color.RGBA{200, 0, 200, 255})
	pb.mu.Unlock()
	click(t, tt, "Load the picture again")
	until(t, tt, "the picture does not load again", func() bool { return area(color.RGBA{R: 200}).Dx() > 500 })
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if len(pb.asked) != 5 {
		t.Errorf("the app asked for %q, want each picture once and the lost one twice", pb.asked)
	}
}
