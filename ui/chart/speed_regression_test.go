package chart

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui/token"
)

// TestReviewChartWideCharFollowedByWideChar checks that paintGrid does not
// erase a width-1 chart cell when the next chart cell is width-2 and sits on
// the continuation cell of an earlier wide character.
func TestReviewChartWideCharFollowedByWideChar(t *testing.T) {
	f := frame(token.TrueColor)
	f.Begin(time.Now())
	f.Text(0, 0, "中", 0, 10)
	if got := f.Buf.At(0, 0); got.Rune != '中' || got.Width != 2 {
		t.Fatalf("setup cell(0,0) = %+v, want wide '中'", got)
	}
	if got := f.Buf.At(1, 0); got.Width != 0 {
		t.Fatalf("setup cell(1,0) = %+v, want continuation", got)
	}

	g := plot.NewGrid(4, 1)
	g.Cells[0] = plot.Cell{Text: "A", Width: 1, Role: plot.Fg}
	g.Cells[1] = plot.Cell{Text: "日", Width: 2, Role: plot.Fg}
	Draw(f, 0, 0, g)

	c0 := f.Buf.At(0, 0)
	c1 := f.Buf.At(1, 0)
	c2 := f.Buf.At(2, 0)
	if c0.Rune != 'A' || c0.Width != 1 {
		t.Fatalf("cell(0,0) = rune %q width %d, want 'A' width 1", rune(c0.Rune), c0.Width)
	}
	if c1.Rune != '日' || c1.Width != 2 {
		t.Fatalf("cell(1,0) = rune %q width %d, want '日' width 2", rune(c1.Rune), c1.Width)
	}
	if c2.Width != 0 {
		t.Fatalf("cell(2,0) width = %d, want 0 (continuation)", c2.Width)
	}
}

// TestChartReplacementRuneCluster checks that a literal U+FFFD cell in a
// plot.Grid matches cell.Table.Cluster handling.
func TestChartReplacementRuneCluster(t *testing.T) {
	f := frame(token.TrueColor)
	f.Begin(time.Now())
	g := plot.NewGrid(2, 1)
	g.Cells[0] = plot.Cell{Text: "\uFFFD", Width: 1, Role: plot.Fg}
	Draw(f, 0, 0, g)
	c := f.Buf.At(0, 0)
	if c.Flags&cell.FlagCluster == 0 {
		t.Fatalf("cell(0,0) flags = %v, want FlagCluster", c.Flags)
	}
	if got := f.Buf.Tab.ClusterOf(c.Rune); got != "\uFFFD" {
		t.Fatalf("cluster = %q, want U+FFFD", got)
	}
}
