package app

import (
	"sort"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func tiledColumns(m *OS) []struct{ X, Y, W, H int } {
	var out []struct{ X, Y, W, H int }
	for _, w := range m.Windows {
		if w.Workspace == m.CurrentWorkspace {
			out = append(out, struct{ X, Y, W, H int }{w.X, w.Y, w.Width, w.Height})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].X < out[j].X })
	return out
}

// TestColumnsScheme_EndToEnd drives the real window path: with
// appearance.tiling_scheme = "columns", each n opens a new equal-width column,
// ctrl+b - stacks inside the column, and closing a pane redistributes.
func TestColumnsScheme_EndToEnd(t *testing.T) {
	m := newStartupOS(t, true, true)
	m.Settings.TilingScheme = config.TilingSchemeColumns
	m.Width, m.Height = 240, 40
	defer closeWindows(m)

	m.applyStartupPreferences()
	m.AddWindow("")
	m.AddWindow("")

	tree := m.WorkspaceTrees[m.CurrentWorkspace]
	if tree == nil || tree.AutoScheme != layout.SchemeColumns {
		t.Fatalf("workspace tree did not pick up the configured scheme: %+v", tree)
	}

	bounds := m.GetBSPBounds()
	gap := m.separatorGap()
	check := func(what string, n int) {
		t.Helper()
		cols := tiledColumns(m)
		if len(cols) != n {
			t.Fatalf("%s: got %d windows, want %d", what, len(cols), n)
		}
		want := (bounds.W - (n-1)*gap) / n
		for i, c := range cols {
			if c.H != bounds.H {
				t.Errorf("%s: column %d is not full height: %+v (bounds %+v)", what, i, c, bounds)
			}
			if c.W < want-1 || c.W > want+1 {
				t.Errorf("%s: column %d is %d wide, want %d±1: %+v", what, i, c.W, want, cols)
			}
		}
	}
	check("three columns", 3)

	m.AddWindow("")
	check("four columns", 4)

	m.SplitFocusedHorizontal()
	if len(m.Windows) != 5 {
		t.Fatalf("expected 5 windows after horizontal split, got %d", len(m.Windows))
	}
	fullHeight := 0
	for _, w := range m.Windows {
		if w.Height == bounds.H {
			fullHeight++
		}
	}
	if fullHeight != 3 {
		t.Errorf("expected 3 full-height columns beside the stack, got %d", fullHeight)
	}
	want := (bounds.W - 3*gap) / 4
	for _, w := range m.Windows {
		if w.Width < want-1 || w.Width > want+1 {
			t.Errorf("after stack: window is %d wide, want %d±1", w.Width, want)
		}
	}

	m.DeleteWindow(m.FocusedWindow)
	m.DeleteWindow(m.FocusedWindow)
	check("after closing two", 3)
}
