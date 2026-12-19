package app

import (
	"regexp"
	"slices"
	"testing"

	"tuios.dev/ui/uitest"
)

var goLine = regexp.MustCompile(`^(\s*)(func|return|package|import) [\w("(*]`)

// TestCodeIsHighlighted fails when a page draws a line of Go source in one
// colour. Every code sample goes through kit.Code, which colours it with
// glint, so a keyword never shares the colour of the word after it.
func TestCodeIsHighlighted(t *testing.T) {
	for pi, name := range PageNames() {
		for _, sz := range [][2]int{{132, 40}, {200, 60}} {
			m := New(sz[0], sz[1])
			m.Show(pi, ThemeIndex("dark"), 0)
			h := uitest.New(m.UI(), sz[0], sz[1], Fitted(ThemeIndex("dark"), 0))
			h.Now = ShotTime
			h.Draw()
			for y, row := range h.Screen() {
				rs := []rune(row)
				for x := 0; x < len(rs); x++ {
					if x > 0 && rs[x-1] != ' ' && rs[x-1] != '│' {
						continue
					}
					loc := goLine.FindStringSubmatchIndex(string(rs[x:]))
					if loc == nil {
						continue
					}
					kx := x + len([]rune(string(rs[x:])[:loc[4]]))
					kw := len([]rune(string(rs[x:])[loc[4]:loc[5]]))
					if h.Cell(kx, y).Style.Fg == h.Cell(kx+kw+1, y).Style.Fg {
						t.Errorf("%s at %dx%d: row %d draws Go source without highlighting: %q", name, sz[0], sz[1], y, string(rs[x:]))
					}
					break
				}
			}
		}
	}
}

func TestSelectPageCopiesCode(t *testing.T) {
	m := New(132, 40)
	pi := slices.Index(PageNames(), "select")
	m.Show(pi, ThemeIndex("dark"), 0)
	u := m.UI()
	h := uitest.New(u, 132, 40, Fitted(ThemeIndex("dark"), 0))
	d := m.demos[pi].(*selectDemo)
	h.Now = ShotTime
	h.Draw()
	x, y, ok := h.Find("return c.N")
	if !ok {
		t.Fatalf("no code on the select page:\n%s", h.Text())
	}
	h.Click(x+1, y)
	h.Click(x+1, y)
	h.Draw()
	h.Press("ctrl+c")
	if got := d.code.Selected(); got != "return" || d.said != "Copied 6 characters." || u.Quit {
		t.Fatalf("a double click selected %q, then ctrl+c said %q and quit %v", got, d.said, u.Quit)
	}
	nx, ny, _ := h.Find("near :=")
	h.Drag(nx, ny, nx+4, ny+1)
	h.Draw()
	if d.said != "" {
		t.Fatalf("a new selection keeps the old notice %q", d.said)
	}
	if got := d.code.Selected(); got != "near := c.N > 0 && y == c.Y && x-c.X <= 1 && c.X-x <= 1\n    if n" {
		t.Fatalf("a drag selected %q", got)
	}
}
