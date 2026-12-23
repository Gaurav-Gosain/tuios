package plot

import (
	"math"
	"strings"
	"testing"
)

func TestNarrowBarsKeepEachName(t *testing.T) {
	b := Bar{Values: []float64{1850, 420, 95, 60, 40}, Labels: []string{"Rent", "Groceries", "Power", "Books", "Phone"}, ShowValues: true, ShortLabels: true, Max: 1850}
	for w := 25; w < 80; w++ {
		g := b.Draw(w, 6, Blocks)
		lines := strings.Split(g.String(), "\n")
		for _, l := range b.Labels {
			if !strings.Contains(lines[5], l[:3]) {
				t.Fatalf("no name %s in\n%s", l, g)
			}
		}
		if g.At(1, 4).Text == g.At(w-2, 4).Text && g.At(w-2, 4).Text == "█" {
			t.Fatalf("40 is as high as a part of 1850:\n%s", g)
		}
	}
}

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
		if !strings.Contains(lines[0], "31") || !strings.Contains(lines[4], "?") || !strings.Contains(lines[4], "0") || !strings.Contains(lines[5], "10 am     12 pm") {
			t.Fatal(g)
		}
		if g.At(1, 0).Role != Fg || g.At(1, 1).Role != Info || g.At(6, 4).Role != Error {
			t.Fatal(g)
		}
		for w := range 20 {
			for h := range 6 {
				b.Draw(w, h, mode)
			}
		}
	}
	b.Labels, b.Values = nil, []float64{31, 9, 14, 23, 8}
	top := func(g *Grid, x int) int {
		for y := range g.H {
			if g.At(x, y).Role == Series1 {
				return y
			}
		}
		return g.H
	}
	b.Roles = nil
	for w := 15; w < 60; w++ {
		g := b.Draw(w, 14, Blocks)
		var starts []int
		for x := range w {
			if g.At(x, g.H-1).Role == Series1 && (x == 0 || g.At(x-1, g.H-1).Role != Series1) {
				starts = append(starts, x)
				y := top(g, x)
				if g.At(x, y).Text != "█" {
					t.Fatalf("a bar ends inside a cell, so its value floats over it:\n%s", g)
				}
			}
		}
		if len(starts) != 5 {
			t.Fatal(g)
		}
		for i := 2; i < 5; i++ {
			if starts[i]-starts[i-1] != starts[1]-starts[0] {
				t.Fatalf("uneven bars at width %d:\n%s", w, g)
			}
		}
	}
	b.Values, b.Labels = []float64{31, math.NaN(), 0}, []string{"10 am", "11 am", "12 pm"}
	b.Format = func(v float64) string { return "$31" }
	if s := b.Draw(30, 6, Blocks).String(); !strings.Contains(s, "$31") || !strings.Contains(s, "12 pm") {
		t.Fatal(s)
	}
}
