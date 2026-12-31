package palette

import "testing"

func TestCompactPaletteFits(t *testing.T) {
	r := setup(t)
	r.open(t)
	for _, sz := range [][2]float32{{640, 400}, {480, 320}, {1440, 900}} {
		r.tt.Resize(sz[0], sz[1])
		r.tt.Frame()
		b, ok := r.tt.Find("Select")
		if !ok || b.Y+b.H > sz[1] || b.Y < 100 {
			t.Errorf("%v selection hint: %v", sz, b)
		}
	}
}
