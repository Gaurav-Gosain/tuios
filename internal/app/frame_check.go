package app

import (
	"fmt"
	"os"
	"sync"

	kcell "tuios.dev/cell"
)

var frameCheckPath = os.Getenv("TUIOS_FRAME_CHECK")

const frameCheckMax = 20

var frameCheckState struct {
	sync.Mutex
	written int
	scratch *frameCanvas
}

func (m *OS) checkFrame(canvas *frameCanvas, ordered []composedLayer, painted bool, grounds *frameGrounds, desktop ground, panes []directPane, kept bool) {
	if frameCheckPath == "" || len(panes) == 0 || m.CopyFlashActive() {
		return
	}
	s := &frameCheckState
	s.Lock()
	defer s.Unlock()
	if s.written >= frameCheckMax {
		return
	}
	if s.scratch == nil || s.scratch.Tab != canvas.Tab || s.scratch.Width() != canvas.Width() || s.scratch.Height() != canvas.Height() {
		s.scratch = newFrameCanvas(canvas.Tab, canvas.fx, canvas.Width(), canvas.Height())
	}
	fresh := s.scratch
	held := m.heldSource(canvas, kept)
	fresh.ClearTo(desktop)
	area := fresh.Bounds()
	var drawn uint64
	for _, cl := range ordered {
		if cl.layer == nil || !cl.bounds.Overlaps(area) {
			continue
		}
		m.drawComposedLayer(fresh, cl, painted, grounds, area)
		if cl.direct == 0 {
			continue
		}
		if bit := uint64(1) << (cl.direct - 1); drawn&bit == 0 {
			paneText(fresh, &panes[cl.direct-1], held, m)
			drawn |= bit
		}
	}
	if len(panes) == 1 && panes[0].lone && drawn == 0 {
		paneText(fresh, &panes[0], held, m)
	}
	for y := range canvas.H {
		drawnRow, freshRow := canvas.Row(y), fresh.Row(y)
		for x := range drawnRow {
			a, b := drawnRow[x], freshRow[x]
			if a != b && a.Width+b.Width > 0 {
				s.written++
				reportFrameMiss(fmt.Sprintf("frame differs from a fresh compose at cell %d,%d (kept %v, %d panes from cells): drawn %q %+v, fresh %q %+v (%d layers)\n",
					x, y, kept, len(panes), canvas.Tab.Text(a), canvas.Tab.StyleOf(a.Style), canvas.Tab.Text(b), canvas.Tab.StyleOf(b.Style), len(ordered)-1))
				return
			}
		}
	}
}

func paneText(fresh *frameCanvas, d *directPane, held *kcell.Buffer, m *OS) {
	if d.held {
		m.paneCells(fresh, d, false, nil, held)
		return
	}
	r := paneContentRect(d.w).Intersect(fresh.Bounds())
	if st, ok := d.w.Terminal.(rowStamper); ok && d.view {
		var pd paneDraw
		n, cols := min(r.Dy(), d.w.Terminal.Height()), min(r.Dx(), d.w.Terminal.Width())
		if d.dim > 0 {
			fg, bg, pal, t, text := m.paneDimParams(d.dim)
			pd.dim.set(fresh.Tab, fg, bg, pal, t, text)
		}
		m.viewPaneRows(fresh, d, &pd, st, r, n, cols, func(int) {})
		return
	}
	fresh.drawText(r, d.w.Terminal.Render())
	g := m.paneGround()
	if !d.links && d.dim == 0 && !g.on() {
		return
	}
	n, cols := min(r.Dy(), d.w.Terminal.Height()), min(r.Dx(), d.w.Terminal.Width())
	row := func(y int) []kcell.Cell { return fresh.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols] }
	var links paneLinks
	var bare [][]paneBareSpan
	if d.links {
		links.on(fresh.Tab)
		bare = m.paneBareRows(d.w, &links, row, cols, n)
	}
	var dim dimCells
	if d.dim > 0 {
		fg, bg, pal, t, text := m.paneDimParams(d.dim)
		dim.set(fresh.Tab, fg, bg, pal, t, text)
	}
	for y := range n {
		if d.links {
			var spans []paneBareSpan
			if bare != nil {
				spans = bare[y]
			}
			links.apply(row(y), spans)
		}
		if d.dim > 0 {
			dim.apply(row(y))
		}
	}
	if g.on() {
		paintGround(&fresh.Buffer, &fresh.fx.ground, r, g)
	}
}

func reportFrameMiss(line string) {
	f, err := os.OpenFile(frameCheckPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}
