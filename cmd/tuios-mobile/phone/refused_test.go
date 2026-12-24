package phone

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestRefusedPicturesSayWhy draws a box with a reason where each refused
// picture would be, in wide, narrow and one-row places.
func TestRefusedPicturesSayWhy(t *testing.T) {
	term := termview.New(58, 26, TermPalette(true), nil)
	send := func(g dc.PaneGraphics) {
		b, err := json.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		term.Apply(dc.PaneFrameGraphics, b)
	}
	send(dc.PaneGraphics{CellWidth: 16, CellHeight: 36})
	for i, c := range []struct{ why, keys string }{
		{dc.PictureNoRight, "s=640,v=180"}, {dc.PictureTooMuch, "s=480,v=144"}, {dc.PictureGone, "s=96,v=108"}, {dc.PictureNotOne, "q=2"},
	} {
		_, _ = term.Write([]byte("$ show " + itoa(i+1) + "\r\n"))
		send(dc.PaneGraphics{Kitty: []byte("Ga=T,f=100," + c.keys + ";"), Refused: c.why, AtCursor: true})
		_, _ = term.Write([]byte("\r\n"))
	}
	_, tt := openWith(t, &artBackend{}, onePane("art"), artPane{term}, 560, 720, 2)
	img := tt.Image()
	if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
		keep(t, img, filepath.Join(dir, "refused.png"))
	}
	n := 0
	want := color.NRGBAModel.Convert(appui.Dark.Raised).(color.NRGBA)
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if c := img.RGBAAt(x, y); c.R == want.R && c.G == want.G && c.B == want.B {
				n++
			}
		}
	}
	if n < 40000 {
		t.Errorf("%d pixels of the box color, want the boxes of four pictures", n)
	}
}

// TestRefusedWordsFitARow: the reason stays between the lines of a box that is
// one short row high.
func TestRefusedWordsFitARow(t *testing.T) {
	for _, h := range []float32{10, 11.5, 14, 18} {
		tt := ui.NewTesterWith(func() {
			ui.Current().SetThemes(themeOf(false, false), themeOf(false, true))
			ui.Box().Style(s.Grow(1)).Draw(func(pt *ui.Painter, _ ui.Rect) {
				drawRefused(pt, ui.Rect{X: 10, Y: 10, W: 160, H: h}, dc.PictureNoRight)
			})
		}, 180, 40, ui.TesterOptions{Dark: true})
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		tt.Frame()
		tt.Frame()
		img := tt.Image()
		if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
			keep(t, img, filepath.Join(dir, "row-"+itoa(int(h))+".png"))
		}
		top, bottom := -1, -1
		for y := range img.Bounds().Dy() {
			for x := 60; x < 320; x++ {
				if img.RGBAAt(x, y).R > 110 {
					if top < 0 {
						top = y
					}
					bottom = y
				}
			}
		}
		from, to := 20, 20+int(2*h)
		if top < 0 || top < from+3 || bottom > to-4 {
			t.Errorf("height %v: the words are on rows %d to %d of a box on rows %d to %d", h, top, bottom, from, to)
		}
	}
}
