package app

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func camOS(t *testing.T, mode string, pct int) (*OS, []*terminal.Window) {
	t.Helper()
	m, wins := tiledZoomOS(t, mode)
	m.Settings.ZoomSize = pct
	return m, wins
}

func zoomAndSettle(m *OS, i int) {
	m.FocusedWindow = i
	m.ToggleZoom()
	m.CompleteAllAnimations()
}

// TestTheCameraKeepsTheGapsTheSize is the property that decided how this is
// built.
//
// The camera used to stretch the tiler's finished rectangles, which scaled the
// gaps between panes along with the panes. A gap is not content: it is the one
// column a shared border is drawn in. At any zoom past about 1.5x that column
// became two, which drew fat dividers under BSP and none at all under
// master-stack, whose divider finder looks for neighbours exactly one gap
// apart. The layout is computed in the larger box instead, so every gap is the
// width the user asked for whatever the camera is doing.
func TestTheCameraKeepsTheGapsTheSize(t *testing.T) {
	for _, mode := range []string{config.LayoutModeBSP, config.LayoutModeMasterStack} {
		t.Run(mode, func(t *testing.T) {
			m, _ := camOS(t, mode, 85)
			m.SharedBorders = true
			m.TileAllWindows()
			m.CompleteAllAnimations()
			gap := m.separatorGap()
			if gap <= 0 {
				t.Fatal("no gap to check")
			}
			plain := smallestGapBetweenPanes(m)

			zoomAndSettle(m, 0)

			if got := smallestGapBetweenPanes(m); got != plain {
				t.Errorf("the closest two panes are %d cells apart under the camera, want the %d they were",
					got, plain)
			}
		})
	}
}

func smallestGapBetweenPanes(m *OS) int {
	best := -1
	for _, a := range m.Windows {
		for _, b := range m.Windows {
			if a == b || a.Workspace != m.CurrentWorkspace || b.Workspace != m.CurrentWorkspace {
				continue
			}
			if b.X <= a.X+a.Width {
				continue
			}
			if a.Y >= b.Y+b.Height || b.Y >= a.Y+a.Height {
				continue
			}
			if d := b.X - (a.X + a.Width); best < 0 || d < best {
				best = d
			}
		}
	}
	return best
}

// TestEverySideWithANeighbourPeeks is the report: zooming the middle pane of a
// grid showed the panes beside it but nothing of the ones above and below.
//
// It was not a rounding slip. A percentage buys very different numbers of cells
// on the two axes, because a screen is far wider in columns than it is tall in
// rows: at 95 percent of a 160 by 42 region the leftover is eight columns and
// two rows, so the sides showed four columns each and the top and bottom showed
// one row each. One row is the neighbour's border and nothing else, which reads
// as a line the layout forgot to remove.
// Master-stack with nine panes is a three by three grid, so its middle pane has
// a neighbour on all four sides. That is the arrangement the report is about
// and the only one where all four can be checked at once: the BSP spiral does
// not make a grid, and its middle pane genuinely has no neighbour on some
// sides.
func TestEverySideWithANeighbourPeeks(t *testing.T) {
	for _, mode := range []string{config.LayoutModeMasterStack} {
		t.Run(mode, func(t *testing.T) {
			m, wins := gridZoomOS(t, mode, 9, 95)
			middle := 4
			zoomAndSettle(m, middle)
			z := wins[middle]

			left := z.X - m.GetLeftMargin()
			right := m.GetLeftMargin() + m.GetContentWidth() - (z.X + z.Width)
			top := z.Y - m.GetTopMargin()
			bottom := m.GetTopMargin() + m.GetUsableHeight() - (z.Y + z.Height)

			for _, side := range []struct {
				name string
				got  int
				want int
			}{{"left", left, config.ZoomPeekColumnsDefault}, {"right", right, config.ZoomPeekColumnsDefault}, {"top", top, zoomPeekMinRows}, {"bottom", bottom, zoomPeekMinRows}} {
				if side.got < side.want {
					t.Errorf("the %s side shows %d cells, want at least %d: the neighbour there is a line rather than a pane",
						side.name, side.got, side.want)
				}
			}
		})
	}
}

// TestZoomPeekColumnsAreConfigurable checks appearance.zoom_peek_columns: a
// larger peek leaves at least that many columns of a neighbour on the left and
// right of the zoomed pane (the rows keep the built-in minimum, so a tall peek
// cannot disable the zoom on a short screen), and an out-of-range value reads
// as the default.
func TestZoomPeekColumnsAreConfigurable(t *testing.T) {
	for _, peek := range []int{0, 2, 5, 10, 20, 40, -5, 100} {
		t.Run(strconv.Itoa(peek), func(t *testing.T) {
			m, wins := gridZoomOS(t, config.LayoutModeMasterStack, 9, 95)
			m.Settings.ZoomPeekColumns = peek
			t.Cleanup(func() { m.Settings.ZoomPeekColumns = config.ZoomPeekColumnsDefault })
			middle := 4
			zoomAndSettle(m, middle)
			z := wins[middle]

			left := z.X - m.GetLeftMargin()
			right := m.GetLeftMargin() + m.GetContentWidth() - (z.X + z.Width)
			top := z.Y - m.GetTopMargin()
			bottom := m.GetTopMargin() + m.GetUsableHeight() - (z.Y + z.Height)

			for _, side := range []struct {
				name string
				got  int
				want int
			}{{"left", left, m.Settings.GetZoomPeekColumns()}, {"right", right, m.Settings.GetZoomPeekColumns()}, {"top", top, zoomPeekMinRows}, {"bottom", bottom, zoomPeekMinRows}} {
				if side.got < side.want {
					t.Errorf("peek %d: the %s side shows %d cells, want at least %d", peek, side.name, side.got, side.want)
				}
			}
		})
	}
}

// TestZoomPeekHoldsAcrossLayouts is the guarantee over the arrangements where
// the pane does not scale with the box: nested BSP splits, shared borders and
// gaps. Every side that has a neighbour shows at least the peek, and above and
// below at least zoomPeekMinRows.
func TestZoomPeekHoldsAcrossLayouts(t *testing.T) {
	for _, mode := range []string{config.LayoutModeBSP, config.LayoutModeMasterStack} {
		for _, shared := range []bool{false, true} {
			t.Run(mode+"/shared="+strconv.FormatBool(shared), func(t *testing.T) {
				var short []string
				for n := 2; n <= 9; n++ {
					m, wins := gridZoomOS(t, mode, n, 95)
					m.SharedBorders = shared
					for _, width := range []int{120, 137, 160, 201, 240} {
						for _, pct := range []int{70, 85, 95, 99} {
							for _, peek := range []int{2, 5, 12} {
								m.Width, m.Settings.ZoomSize, m.Settings.ZoomPeekColumns = width, pct, peek
								for i, w := range wins {
									m.TileAllWindows()
									m.CompleteAllAnimations()
									left, right, top, bottom := neighbourSides(m, w)
									zoomAndSettle(m, i)
									x := w.X - m.GetLeftMargin()
									y := w.Y - m.GetTopMargin()
									for _, side := range []struct {
										name      string
										has       bool
										got, want int
									}{
										{"left", left, x, peek},
										{"right", right, m.GetContentWidth() - x - w.Width, peek},
										{"top", top, y, zoomPeekMinRows},
										{"bottom", bottom, m.GetUsableHeight() - y - w.Height, zoomPeekMinRows},
									} {
										if side.has && side.got < side.want {
											short = append(short, fmt.Sprintf("n=%d width=%d zoom=%d peek=%d pane=%d %s=%d want %d",
												n, width, pct, peek, i, side.name, side.got, side.want))
										}
									}
									m.ToggleZoom()
									m.CompleteAllAnimations()
								}
							}
						}
					}
				}
				if len(short) > 0 {
					t.Errorf("%d sides are short, first %v", len(short), short[:min(len(short), 5)])
				}
			})
		}
	}
}

func neighbourSides(m *OS, w *terminal.Window) (left, right, top, bottom bool) {
	x, y := w.X-m.GetLeftMargin(), w.Y-m.GetTopMargin()
	return x > 0, x+w.Width < m.GetContentWidth(), y > 0, y+w.Height < m.GetUsableHeight()
}

// TestZoomPeekInTheScrollingLayout checks the strip: the zoomed column leaves
// the peek and the gap on each side that has a neighbour.
func TestZoomPeekInTheScrollingLayout(t *testing.T) {
	for _, gap := range []int{0, 2} {
		for _, peek := range []int{2, 5, 20} {
			for _, width := range []int{80, 160, 201} {
				m, wins := tiledZoomOS(t, config.LayoutModeScrolling)
				m.PaneGap, m.Width = gap, width
				m.Settings.ZoomSize, m.Settings.ZoomPeekColumns = 99, peek
				for _, i := range []int{1, 0, len(wins) - 1, 1} {
					m.TileAllWindows()
					m.CompleteAllAnimations()
					m.FocusWindow(i)
					m.RevealFocusedColumn()
					zoomAndSettle(m, i)
					sl := m.GetOrCreateScrollingLayout()
					unzoomed := int(float64(m.PaneWidth()) * sl.DefaultWidth)
					want := min(peek+gap, m.PaneWidth()/4, (m.PaneWidth()-unzoomed)/2)
					col := sl.ColumnContaining(m.GetWindowIntID(wins[i].ID))
					left := wins[i].X - m.PaneLeft()
					right := m.PaneWidth() - left - wins[i].Width
					if col > 0 && left < want {
						t.Errorf("gap=%d peek=%d width=%d column %d: left shows %d", gap, peek, width, col, left)
					}
					if col < len(sl.Columns)-1 && right < want {
						t.Errorf("gap=%d peek=%d width=%d column %d: right shows %d", gap, peek, width, col, right)
					}
					m.ToggleZoom()
					m.CompleteAllAnimations()
				}
			}
		}
	}
}

// TestAHugeZoomPeekKeepsTheZoom: on a narrow screen the peek is held to a
// quarter of the region per side, so the zoomed pane still has half of it. A
// peek of 0 leaves the width to zoom_size.
func TestAHugeZoomPeekKeepsTheZoom(t *testing.T) {
	for _, tc := range []struct{ peek, want int }{{50, 30}, {0, 59}} {
		m, wins := gridZoomOS(t, config.LayoutModeMasterStack, 9, 99)
		m.Width, m.Settings.ZoomPeekColumns = 60, tc.peek
		m.TileAllWindows()
		m.CompleteAllAnimations()
		zoomAndSettle(m, 4)
		if got := wins[4].Width; got < tc.want-1 || got > tc.want+1 {
			t.Errorf("peek %d: the zoomed pane is %d wide, want about %d", tc.peek, got, tc.want)
		}
	}
}

func gridZoomOS(t *testing.T, mode string, n, pct int) (*OS, []*terminal.Window) {
	t.Helper()
	prev := config.Global
	t.Cleanup(func() { config.Global = prev })

	var wins []*terminal.Window
	for i := range n {
		w := newTestWindow(t, string(rune('a'+i))+"0000000000000000000000000000000", 40, 20)
		w.Workspace = 1
		wins = append(wins, w)
	}
	m := &OS{
		Settings: config.Global, Windows: wins, FocusedWindow: 0,
		WorkspaceFocus: map[int]int{}, NumWorkspaces: 9, CurrentWorkspace: 1,
		Width: 160, Height: 44, PendingResizes: map[string][2]int{},
	}
	m.Settings.ZoomSize = pct
	m.Settings.Aspects[config.AspectZoom].Off = true
	m.AutoTiling = true
	switch mode {
	case config.LayoutModeBSP:
		m.UseBSPLayout = true
		for _, w := range wins {
			m.AddWindowToBSPTree(w)
		}
	default:
		m.UseBSPLayout = false
	}
	m.TileAllWindows()
	m.CompleteAllAnimations()
	return m, wins
}
