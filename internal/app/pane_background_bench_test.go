package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// BenchmarkBackgrounds is the keystroke frame and the compositor with every
// background off and with appearance.background painting every surface, the
// rail and the dock included, so the cost of painting everything is read off
// one run. The panes-N cases have the rail on, so they are all composed;
// fullscreen is a lone pane over the whole region with the rail off and the
// dock on, which is the shape the fullscreen fast path takes.
func BenchmarkBackgrounds(b *testing.B) {
	for _, setting := range []string{config.BackgroundOff, "#1e1e2e"} {
		name := "off"
		if setting != config.BackgroundOff {
			name = "all"
		}
		b.Run(name+"/keystroke/fullscreen", func(b *testing.B) {
			m := keystrokeOS(b, 1, realCols, realRows)
			m.Settings.Background = setting
			m.Settings.SidebarEnabled = false
			m.Settings.DockbarPosition = "bottom"
			w := m.Windows[0]
			w.X, w.Y, w.Width, w.Height = 0, m.GetTopMargin(), m.GetRenderWidth(), m.GetUsableHeight()
			w.Resize(w.Width, w.Height)
			fillWindow(b, w, w.ContentWidth(), w.ContentHeight())
			w.MarkPositionDirty()
			sink := newFrameSink(realCols, realRows)
			w.MarkContentDirty()
			sink.emit(string(m.composeView()))
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				w.LockIO()
				_, _ = w.Terminal.Write(fmt.Appendf(nil, "\x1b[2;3H%c", 'a'+byte(i%26)))
				w.UnlockIO()
				w.MarkContentDirty()
				sink.emit(string(m.composeView()))
				i++
			}
		})
		for _, n := range []int{1, 4, 9} {
			b.Run(fmt.Sprintf("%s/keystroke/panes-%d", name, n), func(b *testing.B) {
				m := keystrokeOS(b, n, realCols, realRows)
				m.Settings.Background = setting
				m.Settings.SidebarEnabled = true
				m.Settings.DockbarPosition = "bottom"
				sink := newFrameSink(realCols, realRows)
				for _, w := range m.Windows {
					w.MarkContentDirty()
				}
				sink.emit(string(m.composeView()))
				focused := m.Windows[0]
				i := 0
				b.ReportAllocs()
				for b.Loop() {
					focused.LockIO()
					_, _ = focused.Terminal.Write(fmt.Appendf(nil, "\x1b[2;3H%c", 'a'+byte(i%26)))
					focused.UnlockIO()
					focused.MarkContentDirty()
					sink.emit(string(m.composeView()))
					i++
				}
			})
		}
		for _, n := range []int{1, 4, 9} {
			b.Run(fmt.Sprintf("%s/compositor-all-dirty/windows-%d", name, n), func(b *testing.B) {
				m := benchOS(b, n)
				m.Settings.Background = setting
				b.ReportAllocs()
				for b.Loop() {
					for _, w := range m.Windows {
						w.MarkContentDirty()
					}
					_ = m.GetCanvas(true)
				}
			})
		}
	}
}

// BenchmarkPaneBackground is the keystroke frame and the compositor with the
// pane background off and on, so the cost of the option is read off one run.
// "off" is the number the rest of the render benchmarks already hold; "on" is
// what painting adds. panes-1 is a lone pane that fills the screen, which
// takes the fullscreen fast path with the option off and on.
func BenchmarkPaneBackground(b *testing.B) {
	for _, setting := range []string{config.PaneBackgroundOff, "#1e1e2e"} {
		name := "off"
		if setting != config.PaneBackgroundOff {
			name = "on"
		}
		for _, n := range []int{1, 4, 9} {
			b.Run(fmt.Sprintf("%s/keystroke/panes-%d", name, n), func(b *testing.B) {
				m := keystrokeOS(b, n, realCols, realRows)
				m.Settings.PaneBackground = setting
				if n == 1 {
					m.Settings.SidebarEnabled = false
					w := m.Windows[0]
					w.X, w.Y, w.Width, w.Height = 0, m.GetTopMargin(), m.GetRenderWidth(), m.GetUsableHeight()
					w.MarkPositionDirty()
					if _, ok := m.fullscreenFastWindow(); !ok {
						b.Fatalf("fast path not taken with pane background %q", setting)
					}
				}
				sink := newFrameSink(realCols, realRows)
				for _, w := range m.Windows {
					w.MarkContentDirty()
				}
				sink.emit(string(m.composeView()))
				focused := m.Windows[0]
				i := 0
				b.ReportAllocs()
				for b.Loop() {
					focused.LockIO()
					_, _ = focused.Terminal.Write(fmt.Appendf(nil, "\x1b[2;3H%c", 'a'+byte(i%26)))
					focused.UnlockIO()
					focused.MarkContentDirty()
					sink.emit(string(m.composeView()))
					i++
				}
			})
		}
		for _, n := range []int{1, 4, 9} {
			b.Run(fmt.Sprintf("%s/compositor-all-dirty/windows-%d", name, n), func(b *testing.B) {
				m := benchOS(b, n)
				m.Settings.PaneBackground = setting
				b.ReportAllocs()
				for b.Loop() {
					for _, w := range m.Windows {
						w.MarkContentDirty()
					}
					_ = m.GetCanvas(false)
				}
			})
		}
	}
}

// BenchmarkKeystrokeFrameBackgroundCells measures one typed key on the default
// cell-frame screen path with surface backgrounds off, set to a hex colour,
// set on panes only, and drawn from a theme.
func BenchmarkKeystrokeFrameBackgroundCells(b *testing.B) {
	cases := []struct {
		name  string
		setup func(tb testing.TB, m *OS)
	}{
		{name: "off", setup: func(testing.TB, *OS) {}},
		{name: "background", setup: func(_ testing.TB, m *OS) { m.Settings.Background = "#1e1e2e" }},
		{name: "pane-background", setup: func(_ testing.TB, m *OS) { m.Settings.PaneBackground = "#1e1e2e" }},
		{name: "theme-background", setup: func(tb testing.TB, m *OS) {
			_ = theme.Initialize("catppuccin_mocha")
			tb.Cleanup(func() { _ = theme.Initialize("") })
			m.Settings.Background = config.BackgroundTheme
		}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			out := &countWriter{}
			m := keyPaneOS(b, out)
			tc.setup(b, m)
			m.MarkAllDirty()
			keyFrame(m)
			start := out.n.Load()
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				typeKey(m, i)
				keyFrame(m)
				i++
			}
			m.CloseScreen()
			b.ReportMetric(float64(out.n.Load()-start)/float64(max(i, 1)), "bytes/frame")
		})
	}
}
