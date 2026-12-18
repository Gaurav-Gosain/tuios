package app

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/charmbracelet/colorprofile"
	"tuios.dev/vt"
)

// TestCellPanesMatchTheirText runs two identical clients side by side: one
// with a screen, which draws its panes from their emulator's cells, and one
// without, which draws every pane from its text. Each step writes the same
// bytes to both and requires the same canvas, cell for cell. The cell client
// also runs the frame check, which compares each quiet frame with a fresh
// compose, so a row the kept canvas missed fails too.
func TestCellPanesMatchTheirText(t *testing.T) {
	orig := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = orig })

	cases := []struct {
		name  string
		build func(testing.TB) *OS
	}{
		{"tiled-4", func(tb testing.TB) *OS { return tiledKeystrokeOS(tb, 4, 120, 40) }},
		{"tiled-9", func(tb testing.TB) *OS { return tiledKeystrokeOS(tb, 9, 160, 48) }},
		{"floating-4", func(tb testing.TB) *OS { return keystrokeOS(tb, 4, 120, 40) }},
		{"dock-top-tiled-2", func(tb testing.TB) *OS {
			m := tiledKeystrokeOS(tb, 2, 120, 40)
			m.Settings.DockbarPosition = "top"
			retileFilled(tb, m)
			return m
		}},
		{"rail-tiled-3", func(tb testing.TB) *OS {
			m := tiledKeystrokeOS(tb, 3, 140, 40)
			m.Settings.SidebarEnabled = true
			m.Settings.SidebarPosition = "left"
			m.Settings.SidebarWidth = config.SidebarDefaultWidth
			m.SessionName = "work"
			retileFilled(tb, m)
			return m
		}},
		{"palette-over-tiled-4", func(tb testing.TB) *OS {
			m := tiledKeystrokeOS(tb, 4, 120, 40)
			m.ShowCommandPalette = true
			return m
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			miss := filepath.Join(t.TempDir(), "frame-check")
			prevCheck := frameCheckPath
			frameCheckPath = miss
			t.Cleanup(func() { frameCheckPath = prevCheck })

			cells, text := tc.build(t), tc.build(t)
			wire := &bytes.Buffer{}
			var wireMu sync.Mutex
			cells.UseScreen(writerFunc(func(p []byte) (int, error) {
				wireMu.Lock()
				defer wireMu.Unlock()
				return wire.Write(p)
			}), []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
			t.Cleanup(cells.CloseScreen)
			host := vt.NewEmulator(cells.Width, cells.Height)

			rng := rand.New(rand.NewSource(11))
			fromCells := 0
			for i := range 80 {
				step := paneStep(rng, len(cells.Windows))
				for _, m := range []*OS{cells, text} {
					w := m.Windows[step.pane]
					w.LockIO()
					_, _ = w.Terminal.Write(step.bytes)
					w.UnlockIO()
					w.MarkContentDirty()
					m.renderSkipped = false
				}
				_ = cells.View()
				cells.screen.Commit()
				cells.screen.Sync()
				wireMu.Lock()
				_, _ = host.Write(wire.Bytes())
				wire.Reset()
				wireMu.Unlock()
				if d := hostDiff(host, cells.renderCanvas); d != "" {
					t.Fatalf("step %d (%s into pane %d): the terminal does not show the frame: %s", i, step.name, step.pane, d)
				}
				for _, w := range cells.Windows {
					if pd := cells.direct.draws[w.ID]; pd != nil && pd.gen == cells.direct.gen {
						fromCells++
					}
				}
				_, _ = text.composeFrameParts()
				if d := canvasDiff(cells.renderCanvas, text.renderCanvas); d != "" {
					t.Fatalf("step %d (%s into pane %d): %s", i, step.name, step.pane, d)
				}
			}
			if fromCells == 0 {
				t.Fatal("no pane was drawn from its cells")
			}
			if b, err := os.ReadFile(miss); err == nil && len(b) > 0 {
				t.Fatalf("frame check: %s", b)
			}
		})
	}
}

type paneWrite struct {
	name  string
	pane  int
	bytes []byte
}

func paneStep(rng *rand.Rand, panes int) paneWrite {
	p := rng.Intn(panes)
	switch rng.Intn(7) {
	case 0:
		return paneWrite{"output that scrolls", p, []byte("\x1b[999;1H\r\nnew line\r\nanother")}
	case 1:
		return paneWrite{"colours", p, fmt.Appendf(nil, "\x1b[%d;%dH\x1b[1;38;2;%d;80;200;48;5;%dmhi\x1b[m", 1+rng.Intn(10), 1+rng.Intn(20), rng.Intn(255), rng.Intn(255))}
	case 2:
		return paneWrite{"clear", p, []byte("\x1b[2J\x1b[Hfresh")}
	case 3:
		return paneWrite{"erase line", p, fmt.Appendf(nil, "\x1b[%d;1H\x1b[2K", 1+rng.Intn(10))}
	case 4:
		return paneWrite{"wide", p, fmt.Appendf(nil, "\x1b[%d;%dH\xe4\xb8\x96\xe7\x95\x8c", 1+rng.Intn(10), 1+rng.Intn(20))}
	case 5:
		return paneWrite{"insert line", p, fmt.Appendf(nil, "\x1b[%d;1H\x1b[L", 1+rng.Intn(10))}
	}
	return paneWrite{"key", p, fmt.Appendf(nil, "\x1b[2;3H%c", 'a'+byte(rng.Intn(26)))}
}

func canvasDiff(a, b *frameCanvas) string {
	if a == nil || b == nil {
		return fmt.Sprintf("a canvas is missing (%v, %v)", a != nil, b != nil)
	}
	if a.Width() != b.Width() || a.Height() != b.Height() {
		return fmt.Sprintf("sizes differ: %dx%d and %dx%d", a.Width(), a.Height(), b.Width(), b.Height())
	}
	al, bl := a.testLines(), b.testLines()
	for y := range al {
		for x := range al[y] {
			ca, cb := &al[y][x], &bl[y][x]
			if !ca.Equal(cb) {
				return fmt.Sprintf("cell %d,%d: from cells %q %+v, from text %q %+v", x, y, ca.Content, ca.Style, cb.Content, cb.Style)
			}
		}
	}
	return ""
}

func retileFilled(tb testing.TB, m *OS) {
	tb.Helper()
	m.TileAllWindows()
	m.ApplyPendingResizes()
	for _, w := range m.Windows {
		fillWindow(tb, w, w.ContentWidth(), w.ContentHeight())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func hostDiff(host *vt.Emulator, c *frameCanvas) string {
	cl := c.testLines()
	for y := range cl {
		for x := range cl[y] {
			want := &cl[y][x]
			if want.Width == 0 {
				continue
			}
			got := host.CellAt(x, y)
			wc := want.Content
			if wc == "" {
				wc = " "
			}
			gc := " "
			if got != nil && got.Content != "" {
				gc = got.Content
			}
			if got == nil || gc != wc || !got.Style.Equal(&want.Style) || got.Link.URL != want.Link.URL {
				return fmt.Sprintf("cell %d,%d: terminal %q %+v, frame %q %+v", x, y, gc, got, wc, want.Style)
			}
		}
	}
	return ""
}
