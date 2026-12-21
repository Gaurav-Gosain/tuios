package termio

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

type stalledTerm struct {
	gate chan struct{}
	lockedBuffer
}

func (s *stalledTerm) Write(p []byte) (int, error) {
	<-s.gate
	return s.lockedBuffer.Write(p)
}

func (w *writer) pendingLen() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending)
}

func stalledFrame(i, w, h int) string {
	var b bytes.Buffer
	for y := range h {
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dmframe %d row %d", (i%8)*30, y%8*30, 90, i, y)
		for x := range w / 8 {
			fmt.Fprintf(&b, "\x1b[48;5;%dm%02d", (i+x+y)%16, (i+x)%100)
		}
		b.WriteString("\x1b[m")
		if y < h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// TestStalledClientQueueStaysBounded drives frames at a terminal that does
// not read. The queue must stay under the cap plus one frame, and once the
// terminal reads again it must show the last frame and its modes.
func TestStalledClientQueueStaysBounded(t *testing.T) {
	old := maxPending
	maxPending = 64 << 10
	t.Cleanup(func() { maxPending = old })

	const w, h = 120, 30
	term := &stalledTerm{gate: make(chan struct{})}
	s := New(term, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, Output{Raw: true})
	var last string
	var lastView tea.View
	most := 0
	for i := range 400 {
		last = stalledFrame(i, w, h)
		s.FrameString(last, w, h)
		lastView = tea.View{AltScreen: true, WindowTitle: fmt.Sprintf("t%d", i)}
		if i%2 == 0 {
			lastView.MouseMode = tea.MouseModeAllMotion
			lastView.Cursor = &tea.Cursor{Position: tea.Position{X: 3, Y: 4}, Shape: tea.CursorBar}
		}
		s.Flush(lastView, true)
		s.Commit()
		most = max(most, s.out.pendingLen())
	}
	if most > maxPending+64<<10 {
		t.Fatalf("queue reached %d bytes, cap is %d", most, maxPending)
	}
	close(term.gate)
	s.Sync()
	screen := vt.NewEmulator(w, h)
	_, _ = screen.Write(term.take())
	s.Close()
	want := uv.NewScreenBuffer(w, h)
	uv.NewStyledString(last).Draw(want, want.Bounds())
	for y := range h {
		for x := range w {
			got, exp := screen.CellAt(x, y), want.CellAt(x, y)
			if exp == nil || exp.Content == "" {
				continue
			}
			if got == nil || got.Content != exp.Content || !got.Style.Equal(&exp.Style) {
				t.Fatalf("cell %d,%d: terminal has %+v, the last frame draws %+v", x, y, got, exp)
			}
		}
	}
}

// TestStalledClientHeap reports the heap a terminal that does not read
// costs with the real cap. It is a measure, not a check: go test -run
// StalledClientHeap -v.
func TestStalledClientHeap(t *testing.T) {
	if testing.Short() {
		t.Skip("measure")
	}
	const w, h = 200, 60
	term := &stalledTerm{gate: make(chan struct{})}
	s := New(term, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, Output{Raw: true})
	var ms runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	for i := range 3000 {
		s.FrameString(stalledFrame(i, w, h), w, h)
		s.Flush(tea.View{AltScreen: true}, true)
		s.Commit()
	}
	runtime.GC()
	runtime.ReadMemStats(&ms)
	t.Logf("heap after 3000 frames to a stalled terminal: %.1f MB over the start, queue %d bytes", float64(ms.HeapAlloc-base)/(1<<20), s.out.pendingLen())
	close(term.gate)
	s.Close()
}
