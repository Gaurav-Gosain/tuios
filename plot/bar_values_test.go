package plot

import (
	"math"
	"strings"
	"testing"
)

func TestUprightValues(t *testing.T) {
	b := Bar{Values: []float64{31, math.NaN(), 0}, Labels: []string{"10 am", "11 am", "12 pm"}, Roles: []Role{Info}, Max: 31}
	old := b.Draw(15, 6, Blocks).String()
	if strings.Contains(old, "31") || strings.Contains(old, "?") {
		t.Fatal(old)
	}
	b.ShowValues, b.ShortLabels = true, true
	for _, mode := range []Mode{Blocks, ASCII, Braille} {
		g := b.Draw(15, 6, mode)
		lines := strings.Split(g.String(), "\n")
		if !strings.Contains(lines[0], "31") || !strings.Contains(lines[4], "?") || !strings.Contains(lines[4], "0") || !strings.Contains(lines[5], "10") || strings.Contains(lines[5], "am") {
			t.Fatal(g)
		}
		if g.At(1, 0).Role != Info || g.At(1, 1).Role != Info || g.At(6, 4).Role != Error {
			t.Fatal(g)
		}
		for w := range 20 {
			for h := range 6 {
				b.Draw(w, h, mode)
			}
		}
	}
	b.Format = func(v float64) string { return "$31" }
	if s := b.Draw(30, 6, Blocks).String(); !strings.Contains(s, "$31") || !strings.Contains(s, "12 pm") {
		t.Fatal(s)
	}
}
