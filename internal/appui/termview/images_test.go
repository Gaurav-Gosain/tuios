package termview

import (
	"encoding/json"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func sendGraphics(t *testing.T, term *Term, g daemonclient.PaneGraphics) {
	t.Helper()
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	term.Apply(daemonclient.PaneFrameGraphics, b)
}

// TestRefusedPictureKeepsItsPlace gives the terminal a picture that the daemon
// refused, once in the output and once after a snapshot. The frame carries the
// reason in the cells of the picture, the next text goes under it, and a clear
// removes it.
func TestRefusedPictureKeepsItsPlace(t *testing.T) {
	term := New(60, 20, Palette{}, nil)
	sendGraphics(t, term, daemonclient.PaneGraphics{CellWidth: 10, CellHeight: 20})
	mark := daemonclient.PaneGraphics{Kitty: []byte("Ga=T,f=100,i=7,q=2,s=100,v=60;"), Refused: daemonclient.PictureNoRight}
	mark.AtCursor = true
	_, _ = term.Write([]byte("\x1b[3;5H"))
	sendGraphics(t, term, mark)
	_, _ = term.Write([]byte("X"))
	f := term.Frame()
	if len(f.Images) != 1 {
		t.Fatalf("%d pictures on the frame, want 1", len(f.Images))
	}
	im := f.Images[0]
	if im.Picture.Refused() != daemonclient.PictureNoRight || im.X != 4 || im.Y != 2 || im.W != 10 || im.H != 3 {
		t.Errorf("%q at %v,%v of %vx%v, want no_right at 4,2 of 10x3", im.Picture.Refused(), im.X, im.Y, im.W, im.H)
	}
	if f.Cursor == nil || f.Cursor.X != 15 || f.Cursor.Y != 4 {
		t.Errorf("the text after the picture ends at %+v, want 15,4", f.Cursor)
	}

	_, _ = term.Write([]byte("\x1b[H\x1b[2J"))
	if n := len(term.Frame().Images); n != 0 {
		t.Errorf("%d pictures after a clear", n)
	}

	mark.AtCursor, mark.Row, mark.Col = false, 6, 1
	sendGraphics(t, term, mark)
	f = term.Frame()
	if len(f.Images) != 1 || f.Images[0].Y != 6 || f.Images[0].X != 1 {
		t.Errorf("after a snapshot: %+v, want one picture at 1,6", f.Images)
	}
}

// TestRefusedPictureReplacesTheOldOne sends a picture, and then a refusal for
// the same number. The old pixels do not stay.
func TestRefusedPictureReplacesTheOldOne(t *testing.T) {
	term := New(60, 20, Palette{}, nil)
	sendGraphics(t, term, daemonclient.PaneGraphics{CellWidth: 10, CellHeight: 20})
	_, _ = term.Write([]byte("\x1b_Ga=T,f=24,i=7,q=2,s=1,v=1,C=1;AAAA\x1b\\"))
	if f := term.Frame(); len(f.Images) != 1 || f.Images[0].Picture.Image() == nil {
		t.Fatalf("the first picture does not show: %+v", f.Images)
	}
	sendGraphics(t, term, daemonclient.PaneGraphics{Kitty: []byte("Ga=T,f=24,i=7,q=2,s=1,v=1,C=1;"), Refused: daemonclient.PictureGone, AtCursor: true})
	if f := term.Frame(); len(f.Images) != 1 || f.Images[0].Picture.Refused() != daemonclient.PictureGone {
		t.Errorf("the refusal does not show: %+v", f.Images)
	}
}
