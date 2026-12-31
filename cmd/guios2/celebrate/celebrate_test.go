package celebrate

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func setup(t *testing.T) (*Party, *ui.Tester) {
	p := New()
	tt := ui.NewTester(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		p.View()
	}, 900, 600)
	t.Cleanup(tt.Close)
	return p, tt
}

func TestTheConfettiFallsAndStops(t *testing.T) {
	p, tt := setup(t)
	tt.Frame()
	if p.Live.Peek() || len(p.parts) != 0 {
		t.Fatal("confetti before a start")
	}
	p.Start(true)
	tt.Frame()
	if !p.Live.Peek() || len(p.parts) == 0 {
		t.Fatal("no confetti after a start")
	}
	if n := len(p.parts); n != 360 {
		t.Fatalf("a big start threw %d pieces, want 360", n)
	}
	for range 40 {
		tt.Advance(100 * time.Millisecond)
	}
	tt.Frame()
	if p.Live.Peek() || len(p.parts) != 0 {
		t.Fatal("the confetti did not stop")
	}
}

func TestCelebrationFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	p, tt := setup(t)
	tt.SetScale(2)
	for _, look := range []string{"dark", "light"} {
		tt.SetDark(look == "dark")

		if look == "dark" {
			p.Start(true)
		}
		tt.Frame()
		if look == "dark" {
			tt.Advance(600 * time.Millisecond)
		}
		f, err := os.Create(filepath.Join(dir, "celebrate-"+look+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}
