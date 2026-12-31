package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func cameraRects(m *OS, wins []*terminal.Window) []layout.Rect {
	c := m.zoomCanvasNow
	rects := make([]layout.Rect, len(wins))
	if m.UseBSPLayout {
		placed := m.WorkspaceTrees[m.CurrentWorkspace].ApplyLayout(c.bounds, m.separatorGap())
		for i, w := range wins {
			rects[i] = c.apply(placed[m.GetWindowIntID(w.ID)])
		}
		return rects
	}
	for i, l := range m.tileLayoutsIn(len(wins), c.bounds) {
		rects[i] = c.apply(layout.Rect{X: l.X, Y: l.Y, W: l.Width, H: l.Height})
	}
	return rects
}

func paneRects(wins []*terminal.Window) []layout.Rect {
	rects := make([]layout.Rect, len(wins))
	for i, w := range wins {
		rects[i] = layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
	}
	return rects
}

func screenPicture(m *OS, rects []layout.Rect) string {
	x, y, w, h := m.PaneLeft()-1, m.PaneTop()-1, m.PaneWidth()+2, m.PaneHeight()+2
	cells := make([]byte, w*h)
	paint := func(r layout.Rect, c byte) {
		for row := max(r.Y, y); row < min(r.Y+r.H, y+h); row++ {
			for col := max(r.X, x); col < min(r.X+r.W, x+w); col++ {
				cells[(row-y)*w+col-x] = c
			}
		}
	}
	for i, r := range rects {
		paint(r, 'a'+byte(i))
		paint(layout.Rect{X: r.X, Y: r.Y, W: 1, H: 1}, '1')
		paint(layout.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: 1}, '2')
		paint(layout.Rect{X: r.X, Y: r.Y + r.H - 1, W: 1, H: 1}, '3')
		paint(layout.Rect{X: r.X + r.W - 1, Y: r.Y + r.H - 1, W: 1, H: 1}, '4')
	}
	if !m.UseBSPLayout {
		for _, s := range layout.SplitsBetween(rects, m.separatorGap()) {
			if s.Vertical {
				paint(layout.Rect{X: s.Pos, Y: s.From, W: 1, H: s.To - s.From}, '|')
			} else {
				paint(layout.Rect{X: s.From, Y: s.Pos, W: s.To - s.From, H: 1}, '-')
			}
		}
	}
	return string(cells)
}

// TestAZoomDoesNotBlowUpThePanesOffScreen: the camera lays the panes out in a
// box that can be thousands of cells wide. A pane the zoom hides must keep the
// size of its tile, and one that peeks in must stay about a screen in size.
// What is on the screen, and where focus goes, must be what the whole box
// gives.
func TestAZoomDoesNotBlowUpThePanesOffScreen(t *testing.T) {
	huge, hidden := 0, 0
	for _, mode := range []string{config.LayoutModeBSP, config.LayoutModeMasterStack} {
		for _, shared := range []bool{false, true} {
			for _, gap := range []int{0, 2} {
				for n := 2; n <= 14; n++ {
					m, wins := gridZoomOS(t, mode, n, 95)
					m.SharedBorders, m.PaneGap = shared, gap
					for _, width := range []int{120, 207} {
						m.Width = width
						for i := range wins {
							name := fmt.Sprintf("%s shared=%v gap=%d n=%d width=%d pane=%d", mode, shared, gap, n, width, i)
							m.TileAllWindows()
							m.CompleteAllAnimations()
							tiles := paneRects(wins)
							zoomAndSettle(m, i)
							if !m.zoomCanvasNow.on {
								m.ToggleZoom()
								m.CompleteAllAnimations()
								continue
							}
							full, shown := cameraRects(m, wins), paneRects(wins)
							if got, want := screenPicture(m, shown), screenPicture(m, full); got != want {
								t.Fatalf("%s: the screen changed", name)
							}
							room := 2 * (zoomCropMargin + max(m.separatorGap(), gap))
							for j, r := range shown {
								if r.W > m.PaneWidth()+room || r.H > m.PaneHeight()+room {
									t.Fatalf("%s: pane %d is %dx%d on a %dx%d screen", name, j, r.W, r.H, m.PaneWidth(), m.PaneHeight())
								}
								if full[j].W > 2*m.PaneWidth() || full[j].H > 2*m.PaneHeight() {
									huge++
								}
								f := full[j]
								if f.X+f.W <= m.PaneLeft()-room || f.X >= m.PaneLeft()+m.PaneWidth()+room ||
									f.Y+f.H <= m.PaneTop()-room || f.Y >= m.PaneTop()+m.PaneHeight()+room {
									hidden++
									if r.W != tiles[j].W || r.H != tiles[j].H {
										t.Fatalf("%s: hidden pane %d is %dx%d, its tile is %dx%d", name, j, r.W, r.H, tiles[j].W, tiles[j].H)
									}
								}
								if r.X < f.X || r.Y < f.Y || r.X+r.W > f.X+f.W || r.Y+r.H > f.Y+f.H {
									t.Fatalf("%s: pane %d at %+v leaves its place %+v", name, j, r, f)
								}
							}
							for from := range wins {
								for _, side := range []layout.Side{layout.SideLeft, layout.SideRight, layout.SideUp, layout.SideDown} {
									others := append(append([]layout.Rect{}, full[:from]...), full[from+1:]...)
									want := layout.Neighbour(full[from], others, side, false)
									if want >= from {
										want++
									}
									if got := m.findWindowInDirection(wins[from], side); got != want {
										t.Fatalf("%s: from pane %d side %d focus goes to %d, want %d", name, from, side, got, want)
									}
								}
							}
							m.ToggleZoom()
							m.CompleteAllAnimations()
							for j, r := range paneRects(wins) {
								if r != tiles[j] {
									t.Fatalf("%s: after the zoom pane %d is at %+v, want %+v", name, j, r, tiles[j])
								}
							}
						}
					}
				}
			}
		}
	}
	if huge < 1000 || hidden < 1000 {
		t.Fatalf("only %d panes were huge and %d hidden", huge, hidden)
	}
}
