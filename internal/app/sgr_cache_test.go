package app

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A cached run is the string lipgloss renders for the same style and text,
// on a miss and on a hit, and a new colour gives a new string.
func TestSGRRunMatchesLipgloss(t *testing.T) {
	cols := []color.Color{nil, lipgloss.Color("62"), lipgloss.Color("#ff8800"), color.RGBA{R: 1, G: 2, B: 3, A: 255}}
	for _, fg := range cols {
		for _, bg := range cols {
			for _, bold := range []bool{false, true} {
				st := sgrStyle{fg: fg, bg: bg, bold: bold}
				want := lipgloss.NewStyle()
				if fg != nil {
					want = want.Foreground(fg)
				}
				if bg != nil {
					want = want.Background(bg)
				}
				want = want.Bold(bold)
				w := want.Render("╭" + strings.Repeat("─", 7) + "╮")
				for range 2 {
					if got := sgrRun(st, "╭", "─", 7, "╮"); got != w {
						t.Fatalf("fg %v bg %v bold %v: got %q, want %q", fg, bg, bold, got, w)
					}
				}
			}
		}
	}
	if sgrFg(lipgloss.Color("1"), "x") == sgrFg(lipgloss.Color("2"), "x") {
		t.Fatal("two colours share one cached run")
	}
}

func TestSideCellsMatchAnsiStyle(t *testing.T) {
	col := lipgloss.Color("#123456")
	var st ansi.Style
	st = st.ForegroundColor(ansi.Color(col))
	for range 2 {
		l, r := cachedSideCells(col, "│", "┃")
		if l != st.Styled("│") || r != st.Styled("┃") {
			t.Fatalf("side cells %q %q differ from the ansi style", l, r)
		}
	}
}

// The cache stays bounded however many distinct runs a session draws.
func TestSGRCacheIsBounded(t *testing.T) {
	for n := range 3 * sgrCacheMax {
		sgrRun(sgrStyle{}, "", "─", n, "")
	}
	sgrCache.Lock()
	defer sgrCache.Unlock()
	if len(sgrCache.runs) > sgrCacheMax {
		t.Fatalf("the cache holds %d runs, want at most %d", len(sgrCache.runs), sgrCacheMax)
	}
}
