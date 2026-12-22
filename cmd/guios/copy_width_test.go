package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func TestCopyGridWidth(t *testing.T) {
	a := paletteTestApp()
	a.set.FontSize = 14
	a.set.LineHeight = 1
	a.cmScale = 1
	line := strings.Repeat("0", 40)
	cm := &copyMode{rows: [][]rune{[]rune(line)}, cols: 40, shown: 5}
	tt := ui.NewTester(func(c *ui.Context) { a.copyView(c, paletteFor(c), cm) }, 600, 180)
	tt.Frame()
	if r, ok := tt.Find(line); !ok || r.W < 359 || r.W > 361 {
		t.Fatalf("40 cells at 9 points: %v, found %v", r, ok)
	}
}
