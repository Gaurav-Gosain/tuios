package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestHomeSelectionInset(t *testing.T) {
	r := open(t, smallPages[0].device)
	r.SetScale(2)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.tap("Change the look of Home")
	r.settle()
	b := r.starts("Needs you,").UnclippedBounds
	img := r.Image()
	x, y := int((b.X+50)*2), int((b.Y+b.H-9)*2)
	fill := img.At(x, y-10)
	for dy := -3; dy <= 5; dy++ {
		if contrast(img.At(x-15, y+dy), fill) > 2 {
			t.Fatalf("The check touches the edge of the badge at %d, %d in %v.", x-15, y+dy, b)
		}
	}
}
