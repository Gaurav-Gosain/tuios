package layout

import (
	"strconv"
	"testing"
)

func TestDensePageFollowsFocus(t *testing.T) {
	for _, n := range []int{4, 8, 12, 20, 40} {
		for _, size := range [][2]float32{{460, 380}, {1190, 810}} {
			in := Input{W: size[0], H: size[1], Gap: 12}
			for i := range n {
				in.Panes = append(in.Panes, strconv.Itoa(i))
			}
			for _, id := range in.Panes {
				in.Focus = id
				r := Fit(in, Result{Rects: map[string]Rect{id: {H: 10}}}, 18.9)
				if r.Rects[id].H < 138 || (len(r.Rects) < n && r.PageSize == 0) {
					t.Fatal(r)
				}
				for _, rect := range r.Rects {
					if rect.W < 156 || rect.H < 138 || rect.X+rect.W > in.W+1 || rect.Y+rect.H > in.H+1 {
						t.Fatal(rect)
					}
				}
			}
		}
	}
}
