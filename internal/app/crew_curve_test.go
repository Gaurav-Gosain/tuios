//go:build unix

package app

import (
	"image"
	"io"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/colorprofile"
)

// TestCrewCurveStaysBetweenSamples draws random samples as a curve. The curve
// must go through each sample, stay between two samples that follow each other,
// and be absent where nothing was measured.
func TestCrewCurveStaysBetweenSamples(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		n := 1 + rng.IntN(24)
		vals := make([]float64, n)
		for i := range vals {
			vals[i] = rng.Float64() * 120
			if rng.IntN(4) == 0 {
				vals[i] = -1
			}
		}
		size := image.Pt(n*(3+rng.IntN(20)), 8+rng.IntN(80))
		const full, line = 100, 1.5
		high := func(i int) float64 { return float64(size.Y) - line/2 - min(vals[i]/full, 1)*(float64(size.Y)-line) }
		step := size.X / n
		for x, y := range crewHeights(size, line, vals, full) {
			i := x / step
			if vals[i] < 0 {
				if y >= 0 {
					t.Fatalf("%v: column %d has the height %v, but nothing was measured there", vals, x, y)
				}
				continue
			}
			j := i - 1
			if 2*(x%step)+1 >= step {
				j = i + 1
			}
			if j < 0 || j >= n || vals[j] < 0 {
				j = i
			}
			if lo, hi := min(high(i), high(j)), max(high(i), high(j)); y < lo-1e-6 || y > hi+1e-6 {
				t.Fatalf("%v: column %d is at %v, outside of the samples %v to %v", vals, x, y, lo, hi)
			}
		}
	}
}

// TestCrewCurvesGoOutOnce shows the map on a terminal with pictures. A new
// frame with the same samples must send no picture, one new sample must send
// only the graphs that contain it, and the closed view must leave no picture.
func TestCrewCurvesGoOutOnce(t *testing.T) {
	prev := theme.ColorProfile()
	theme.SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() { theme.SetColorProfile(prev) })
	m := crewMapOS(t, 200, 55, []int{-1, 0, 0, 0, 1, 1, 1, 2, 2, 3})
	m.Caps = &HostCapabilities{KittyGraphics: true, KittyPlaceholders: true, HostPlaceholders: true, CellWidth: 10, CellHeight: 20}
	m.KittyPassthrough = newTestKittyPassthrough(t)
	m.PostRenderWriter = NewPostRenderWriter(io.Discard)
	sent := func() string {
		t.Helper()
		m.Inbox.ck.mp.changed()
		m.renderInbox()
		m.flushReplyPreviewForFrame()
		w := m.PostRenderWriter
		w.mu.Lock()
		defer w.mu.Unlock()
		out := string(w.pending)
		w.pending = nil
		return out
	}
	first := strings.Count(sent(), "a=t,")
	if first < 4 {
		t.Fatalf("the map sent %d pictures, want one for each graph", first)
	}
	if out := sent(); out != "" {
		t.Fatalf("a frame with the same samples sent %d bytes", len(out))
	}
	u := m.Inbox.ck.mp.hosts[""].samples["agent-4"]
	cpu := *u.points[0].CPU + 90
	u.points[0].CPU = &cpu
	if n := strings.Count(sent(), "a=t,"); n == 0 || n >= first {
		t.Fatalf("one new sample sent %d of %d pictures", n, first)
	}
	m.ShowInbox = false
	m.flushReplyPreviewForFrame()
	m.PostRenderWriter.mu.Lock()
	gone := strings.Count(string(m.PostRenderWriter.pending), "a=d,d=I,")
	m.PostRenderWriter.mu.Unlock()
	if gone != first {
		t.Fatalf("the closed view removed %d of %d pictures", gone, first)
	}
}
