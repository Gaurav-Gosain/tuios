package phone

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestRefusedPicturesSayWhy draws a box with a reason where each refused
// picture would be, in wide, narrow and one-row places.
func TestRefusedPicturesSayWhy(t *testing.T) {
	st := NewStyle(true)
	term := termview.New(58, 26, TermPalette(st), nil)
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
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.SystemDark = true
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
	tt := ui.NewTesterWith(a.View, 560, 720, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	for range 4 {
		tt.Frame()
	}
	img := tt.Image()
	if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
		keep(t, img, filepath.Join(dir, "refused.png"))
	}
	n := 0
	want := st.Raised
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
