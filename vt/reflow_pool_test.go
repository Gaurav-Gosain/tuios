package vt

import (
	"testing"
)

func TestReflowPoolReleasesShortenedSlices(t *testing.T) {
	cells := []cell{{r: 'a' ^ runeBias}}
	sc := &reflowScratch{
		grid:  cells[:0],
		lines: []logicalLine{{segs: [][]cell{cells}}},
		cnt:   &reflowScratch{segs: [][]cell{cells}},
	}
	sc.lines = sc.lines[:0]
	sc.cnt.segs = sc.cnt.segs[:0]
	clearReflowScratch(sc)
	if sc.lines[:1][0].segs != nil || sc.cnt.segs[:1][0] != nil {
		t.Fatal("the pool still holds references to the previous pane")
	}
}

func TestReflowRemapSurvivesOtherPanes(t *testing.T) {
	e := NewEmulator(10, 4)
	_, _ = e.WriteString("0123456789abcdef\r\nsecond")
	var remap func(int) int
	e.SetReflowFunc(func(f func(int) int) { remap = f })
	e.Resize(5, 4)
	if remap == nil {
		t.Fatal("resize did not report a row mapping")
	}
	want := []int{remap(0), remap(1), remap(2), remap(3)}
	for width := 3; width <= 12; width++ {
		other := NewEmulator(16, 5)
		_, _ = other.WriteString("other pane output\r\nmore output")
		other.Resize(width, 6)
	}
	for row, mapped := range want {
		if got := remap(row); got != mapped {
			t.Errorf("row %d moved from %d to %d", row, mapped, got)
		}
	}
}
