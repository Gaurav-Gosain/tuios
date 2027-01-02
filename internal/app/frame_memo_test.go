package app

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// The frame skips its search for sixel cells while the table holds no sixel
// marker. The watch must say so for every order of clusters, with an empty
// cluster among them, across a reset and for another table.
func TestMarkerWatchFindsEveryMarker(t *testing.T) {
	r := rand.New(rand.NewPCG(75, 1))
	words := []string{"", "👩‍🚀", "क्षि", "🇮🇳"}
	tabs := []*kcell.Table{kcell.NewTable(), kcell.NewTable()}
	held := map[*kcell.Table]bool{}
	var w markerWatch
	yes, no := 0, 0
	for i := range 20000 {
		tab := tabs[r.IntN(2)]
		switch n := r.IntN(40); {
		case n == 0:
			tab.Reset()
			held[tab] = false
		case n == 1:
			tab.Cluster(vt.SixelMarker(uint32(1+i), r.IntN(9), r.IntN(9)))
			held[tab] = true
		case n < 20:
			tab.Cluster(words[r.IntN(len(words))])
		case n < 30:
			tab.Cluster(fmt.Sprintf("x%d%c", i, 0x301))
		}
		got := w.holds(tab)
		if got != held[tab] {
			t.Fatalf("step %d: the watch says %v, the table says %v", i, got, held[tab])
		}
		if got {
			yes++
		} else {
			no++
		}
	}
	if yes < 1000 || no < 1000 {
		t.Fatalf("the steps are lopsided: %d with a marker, %d without", yes, no)
	}
}

// A title and the window buttons are the strings that lipgloss renders for
// the same styles, at every colour depth, focused and not.
func TestTitleRunsMatchLipgloss(t *testing.T) {
	before := theme.Depth()
	t.Cleanup(func() { chromekit.SetDepth(before) })
	for _, depth := range []chromekit.Depth{chromekit.Depth16, before} {
		chromekit.SetDepth(depth)
		for _, col := range []color.Color{lipgloss.Color("4"), lipgloss.Color("62"), lipgloss.Color("#ff8800"), color.RGBA{R: 9, G: 20, B: 30, A: 255}} {
			for _, focused := range []bool{false, true} {
				for _, state := range []string{"", "working", "needs_input"} {
					mark := agentStateIndicator(state)
					for _, name := range []string{"build", mark + " build", "日本 x", "a\tb"} {
						ref := func(st lipgloss.Style) lipgloss.Style {
							if focused {
								st = st.Bold(true).Underline(depth == chromekit.Depth16)
							}
							return st
						}
						join := func(st, glyph lipgloss.Style) string {
							if mark == "" || !strings.HasPrefix(name, mark) {
								return st.Render(" " + name + " ")
							}
							return st.Render(" ") + glyph.Render(mark) + st.Render(strings.TrimPrefix(name, mark)+" ")
						}
						ink := agentGlyphColor(state, theme.UIPtr())
						badge := join(ref(lipgloss.NewStyle().Foreground(theme.ContrastText(col)).Background(col)),
							lipgloss.NewStyle().Background(col).Foreground(theme.ReadableAt(ink, col, theme.MarkFloor)).Bold(true))
						plain := join(ref(lipgloss.NewStyle().Foreground(col)), lipgloss.NewStyle().Foreground(ink).Bold(true))
						for range 2 {
							if got := titleBadgeText(name, state, col, focused); got != badge {
								t.Fatalf("badge %q %q focused %v depth %v:\n got %q\nwant %q", name, state, focused, depth, got, badge)
							}
							if got := titlePlainText(name, state, col, focused); got != plain {
								t.Fatalf("plain %q %q focused %v depth %v:\n got %q\nwant %q", name, state, focused, depth, got, plain)
							}
						}
					}
				}
			}
		}
	}
}

// A kept width is the width lipgloss measures, on a miss and on a hit, and the
// store stays bounded.
func TestTextWidthMatchesLipgloss(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	for _, s := range []string{"", " ", "abc", "日本", "👩‍🚀", "a\nlonger", "\t", red.Render("日本 x"), strings.Repeat("é", 900)} {
		for range 2 {
			if got, want := textWidth(s), lipgloss.Width(s); got != want {
				t.Fatalf("width of %q is %d, want %d", s, got, want)
			}
		}
	}
	for i := range 3 * textWidthMax {
		textWidth(fmt.Sprint("n", i))
	}
	textWidths.Lock()
	defer textWidths.Unlock()
	if len(textWidths.m) > textWidthMax {
		t.Fatalf("the store holds %d widths, want at most %d", len(textWidths.m), textWidthMax)
	}
}
