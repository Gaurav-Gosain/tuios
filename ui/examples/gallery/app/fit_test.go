package app

import (
	"fmt"
	"testing"

	"tuios.dev/ui/uitest"
)

var sizes = [][2]int{{80, 24}, {100, 30}, {120, 40}, {160, 45}}

func TestEveryPageFits(t *testing.T) {
	for pi, name := range PageNames() {
		for _, sz := range sizes {
			for ti, th := range ThemeNames() {
				for di, d := range Depths {
					t.Run(fmt.Sprintf("%s/%dx%d/%s/%s", name, sz[0], sz[1], th, d), func(t *testing.T) {
						m := New(sz[0], sz[1])
						m.Show(pi, ti, di)
						h := uitest.New(m.UI(), sz[0], sz[1], Fitted(ti, di))
						h.Now = ShotTime
						h.Draw()
						for _, p := range h.Check() {
							t.Error(p)
						}
					})
				}
			}
		}
	}
}

func TestHeaderTabsPickAPage(t *testing.T) {
	m := New(80, 24)
	m.Show(0, 0, 0)
	h := uitest.New(m.UI(), 80, 24, Fitted(0, 0))
	r, ok := h.Part(m.header.ID.Sub(1))
	if !ok {
		t.Fatal("the second page tab has no region at 80 columns")
	}
	h.Click(r.Rect.X+1, r.Rect.Y)
	if m.page != 1 {
		t.Fatalf("a click on the list tab shows page %d", m.page)
	}
	h.Press("tab")
	if m.page != 2 {
		t.Fatalf("tab shows page %d", m.page)
	}
	if _, _, ok := h.Find("dark · truecolor"); !ok {
		t.Fatalf("no theme label at 80 columns:\n%s", h.Screen()[0])
	}
}
