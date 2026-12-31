package layout

import (
	"image"
	"testing"
)

var pipSize, pipLeast = image.Pt(40, 12), image.Pt(12, 3)

func TestPiPBoxPlacement(t *testing.T) {
	region := image.Rect(10, 1, 110, 41)
	cases := []struct {
		corner PiPCorner
		want   image.Rectangle
	}{
		{PiPBottomRight, image.Rect(69, 28, 109, 40)},
		{PiPBottomLeft, image.Rect(11, 28, 51, 40)},
		{PiPTopRight, image.Rect(69, 2, 109, 14)},
		{PiPTopLeft, image.Rect(11, 2, 51, 14)},
	}
	for _, tc := range cases {
		got, ok := PiPBox(region, pipSize, pipLeast, tc.corner)
		if !ok || got != tc.want {
			t.Errorf("corner %d: box %v ok %v, want %v", tc.corner, got, ok, tc.want)
		}
		if !got.In(region.Inset(PiPMargin)) {
			t.Errorf("corner %d: box %v leaves the region less its margin %v", tc.corner, got, region.Inset(PiPMargin))
		}
	}

	small := image.Rect(0, 0, 30, 10)
	got, ok := PiPBox(small, pipSize, pipLeast, PiPBottomRight)
	if !ok || got != image.Rect(1, 1, 29, 9) {
		t.Errorf("small region: box %v ok %v, want (1,1)-(29,9)", got, ok)
	}

	if got, ok := PiPBox(image.Rect(0, 0, pipLeast.X+1, 20), pipSize, pipLeast, PiPBottomRight); ok {
		t.Errorf("a region %d wide gave a box %v", pipLeast.X+1, got)
	}
	if got, ok := PiPBox(image.Rect(0, 0, 80, pipLeast.Y+1), pipSize, pipLeast, PiPBottomRight); ok {
		t.Errorf("a region %d tall gave a box %v", pipLeast.Y+1, got)
	}
}

func TestPiPCornerAvoidsTheCursor(t *testing.T) {
	region := image.Rect(0, 0, 120, 40)
	br, _ := PiPBox(region, pipSize, pipLeast, PiPBottomRight)
	bl, _ := PiPBox(region, pipSize, pipLeast, PiPBottomLeft)
	tr, _ := PiPBox(region, pipSize, pipLeast, PiPTopRight)
	cell := func(p image.Point) image.Rectangle { return image.Rect(p.X, p.Y, p.X+1, p.Y+1) }
	inBR := image.Pt(br.Min.X+3, br.Max.Y-1)
	inBL := image.Pt(bl.Min.X+3, bl.Max.Y-1)
	longLine := image.Rect(1, br.Max.Y-1, br.Min.X+5, br.Max.Y)
	shortLine := image.Rect(1, br.Max.Y-1, 50, br.Max.Y)

	cases := []struct {
		name               string
		current, preferred PiPCorner
		clear              image.Rectangle
		want               PiPCorner
	}{
		{"no cursor stays", PiPBottomRight, PiPBottomRight, image.Rectangle{}, PiPBottomRight},
		{"cursor elsewhere stays", PiPBottomRight, PiPBottomRight, cell(image.Pt(60, 20)), PiPBottomRight},
		{"cursor in the box moves along the edge", PiPBottomRight, PiPBottomRight, cell(inBR), PiPBottomLeft},
		{"cursor on the box's corner cell moves", PiPBottomRight, PiPBottomRight, cell(br.Min), PiPBottomLeft},
		{"cursor next to the box stays", PiPBottomRight, PiPBottomRight, cell(image.Pt(br.Min.X-1, br.Min.Y)), PiPBottomRight},
		{"moved box does not jump back", PiPBottomLeft, PiPBottomRight, cell(image.Pt(60, 20)), PiPBottomLeft},
		{"moved box moves on when reached", PiPBottomLeft, PiPBottomRight, cell(inBL), PiPBottomRight},
		{"top-left preference mirrors", PiPTopLeft, PiPTopLeft, cell(image.Pt(2, 3)), PiPTopRight},
		{"cursor in top-right from bottom-right is fine", PiPBottomRight, PiPBottomRight, cell(tr.Min), PiPBottomRight},
		{"a typed line that reaches the box goes over the top", PiPBottomRight, PiPBottomRight, longLine, PiPTopRight},
		{"a typed line short of the box stays", PiPBottomRight, PiPBottomRight, shortLine, PiPBottomRight},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := PlacePiP(region, pipSize, pipLeast, tc.current, tc.preferred, tc.clear)
			if !ok || got != tc.want {
				t.Fatalf("corner %d ok %v, want %d", got, ok, tc.want)
			}
			box, _ := PiPBox(region, pipSize, pipLeast, got)
			if box.Overlaps(tc.clear) {
				t.Fatalf("the box %v covers %v", box, tc.clear)
			}
		})
	}

	tight := image.Rect(0, 0, 30, 10)
	if c, ok := PlacePiP(tight, pipSize, pipLeast, PiPBottomRight, PiPBottomRight, cell(image.Pt(15, 5))); ok {
		t.Fatalf("every corner covers the cursor, yet corner %d was chosen", c)
	}
}
