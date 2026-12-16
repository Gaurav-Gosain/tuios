package app

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func hitBenchOS(tb testing.TB) *OS {
	tb.Helper()
	m := benchOS(tb, 4)
	m.UserConfig = config.DefaultConfig()
	m.Windows[3].Minimized = true
	m.Windows[3].CustomName = "build"
	return m
}

func hitBenchFiles(tb testing.TB, m *OS) {
	tb.Helper()
	dir := tb.TempDir()
	for _, n := range []string{"a.go", "b.go", "c.md", "d.txt", "e"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	feed(m, m.openFilesViewAt("", dir, ""))
	m.composeView()
}

func feed(m *OS, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			feed(m, c)
		}
	default:
		_, _ = m.Update(msg)
	}
}

// BenchmarkFrameHits is the cost of the mouse's hit record: the frames that
// fill it (the palette and the files view over four panes with a dock) and a
// pointer sweep that asks it at every cell of the screen or the dock row.
func BenchmarkFrameHits(b *testing.B) {
	prev := theme.CurrentThemeID()
	_ = theme.Initialize("catppuccin_mocha")
	b.Cleanup(func() { _ = theme.Initialize(prev) })

	b.Run("compose/idle", func(b *testing.B) {
		m := hitBenchOS(b)
		m.composeView()
		b.ReportAllocs()
		for b.Loop() {
			m.Windows[0].MarkContentDirty()
			_ = m.composeView()
		}
	})
	b.Run("compose/palette", func(b *testing.B) {
		m := hitBenchOS(b)
		m.ShowCommandPalette = true
		m.composeView()
		b.ReportAllocs()
		for b.Loop() {
			m.Windows[0].MarkContentDirty()
			_ = m.composeView()
		}
	})
	b.Run("compose/files", func(b *testing.B) {
		m := hitBenchOS(b)
		hitBenchFiles(b, m)
		b.ReportAllocs()
		for b.Loop() {
			m.Windows[0].MarkContentDirty()
			_ = m.composeView()
		}
	})
	b.Run("pointer/palette", func(b *testing.B) {
		m := hitBenchOS(b)
		m.ShowCommandPalette = true
		m.composeView()
		w, h := m.GetRenderWidth(), m.GetRenderHeight()
		b.ReportAllocs()
		for b.Loop() {
			for y := range h {
				for x := range w {
					m.OverlayMouseMotion(x, y)
				}
			}
		}
	})
	b.Run("pointer/dock", func(b *testing.B) {
		m := hitBenchOS(b)
		m.composeView()
		y := m.GetDockbarContentYPosition()
		w := m.GetRenderWidth()
		b.ReportAllocs()
		for b.Loop() {
			for x := range w {
				_ = m.DockItemAt(x, y)
				_ = m.DockButtonAt(x, y)
				_ = m.DockCustomComponentAt(x, y)
				_ = m.DockWorkspaceAt(x, y)
			}
		}
	})
}

// TestFrameHitsAllocateNothingOnceWarm: refilling the hit record for the
// palette, the files view and the dock, and asking it at every cell, makes no
// allocation once the slots have grown to fit a frame.
func TestFrameHitsAllocateNothingOnceWarm(t *testing.T) {
	m := hitBenchOS(t)
	m.ShowCommandPalette = true
	hitBenchFiles(t, m)
	m.composeView()
	if len(m.OverlayHits) < 2 {
		t.Fatalf("setup: %d overlay panels drawn, want the palette and the files view", len(m.OverlayHits))
	}
	panels := append([]overlayPanelHit(nil), m.OverlayHits...)
	w, h := m.GetRenderWidth(), m.GetRenderHeight()
	dockY := m.GetDockbarContentYPosition()
	refill := func() {
		m.hits.begin()
		m.clearOverlayHits()
		for _, p := range panels {
			m.addOverlayPanel(p)
		}
		m.putFilesHits(m.overlayZ(overlayKindFiles))
		m.putDockHits()
		for y := range h {
			for x := range w {
				_, _, _ = m.overlayPartAt(x, y)
				_, _ = m.filesPartAt(x, y)
				_ = m.filesSideAt(x, y)
			}
		}
		for x := range w {
			_ = m.DockItemAt(x, dockY)
			_ = m.DockButtonAt(x, dockY)
			_ = m.DockWorkspaceAt(x, dockY)
		}
	}
	refill()
	if n := testing.AllocsPerRun(5, refill); n != 0 {
		t.Fatalf("refilling and reading the hit record made %.0f allocations, want 0", n)
	}
}
