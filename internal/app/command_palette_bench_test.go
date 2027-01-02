package app

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func newPaletteBenchOS() *OS {
	cfg := config.DefaultConfig()
	settings := config.Resolve(cfg, config.Overrides{NoAnimations: true})
	kr := config.NewKeybindRegistry(cfg)
	return NewOS(OSOptions{
		Client:          ClientLocal,
		UserConfig:      cfg,
		Settings:        &settings,
		KeybindRegistry: kr,
		Width:           200,
		Height:          55,
	})
}

func BenchmarkOpenCommandPalette(b *testing.B) {
	b.Run("open-empty", func(b *testing.B) {
		m := newPaletteBenchOS()
		m.OpenCommandPalette()
		_ = m.filteredPaletteItems()
		m.CloseCommandPalette()
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			m.OpenCommandPalette()
			if len(m.filteredPaletteItems()) == 0 {
				b.Fatal("empty palette")
			}
			m.CloseCommandPalette()
		}
	})

	b.Run("open-search-command", func(b *testing.B) {
		m := newPaletteBenchOS()
		m.OpenCommandPalette()
		m.paletteList.Query.Set("split")
		_ = m.filteredPaletteItems()
		m.CloseCommandPalette()
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			m.OpenCommandPalette()
			m.paletteList.Query.Set("split")
			if len(m.filteredPaletteItems()) == 0 {
				b.Fatal("no command match")
			}
			m.CloseCommandPalette()
		}
	})

	b.Run("open-search-setting", func(b *testing.B) {
		m := newPaletteBenchOS()
		m.OpenCommandPalette()
		m.paletteList.Query.Set("pane background")
		_ = m.filteredPaletteItems()
		m.CloseCommandPalette()
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			m.OpenCommandPalette()
			m.paletteList.Query.Set("pane background")
			got := m.filteredPaletteItems()
			if len(got) == 0 || !got[0].Setting {
				b.Fatal("setting not found")
			}
			m.CloseCommandPalette()
		}
	})

	b.Run("open-search-keybind-control", func(b *testing.B) {
		m := newPaletteBenchOS()
		m.OpenCommandPalette()
		m.paletteList.Query.Set("#split")
		_ = m.filteredPaletteItems()
		m.CloseCommandPalette()
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			m.OpenCommandPalette()
			m.paletteList.Query.Set("#split")
			if len(m.filteredPaletteItems()) == 0 {
				b.Fatal("no keybind match")
			}
			m.CloseCommandPalette()
		}
	})
}

func TestColdOpenCommandPaletteTiming(t *testing.T) {
	if os.Getenv("TUIOS_BENCH_COLD") == "" {
		t.Skip("set TUIOS_BENCH_COLD=1 to measure cold palette open")
	}
	m := newPaletteBenchOS()
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	t0 := time.Now()
	m.OpenCommandPalette()
	got := m.filteredPaletteItems()
	t1 := time.Now()
	runtime.ReadMemStats(&m1)
	if len(got) == 0 {
		t.Fatal("empty palette")
	}
	fmt.Printf("COLD_PALETTE open_ns=%d alloc_bytes=%d mallocs=%d rows=%d\n",
		t1.Sub(t0).Nanoseconds(), m1.TotalAlloc-m0.TotalAlloc, m1.Mallocs-m0.Mallocs, len(got))
}

func paletteRowSummary(items []CommandPaletteItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = fmt.Sprintf("%s|%s|%s|%t|%v", it.Category, it.Name, it.Shortcut, it.Setting, it.Match)
	}
	return out
}

func eagerFilteredPalette(m *OS, query string) []CommandPaletteItem {
	ref := newPaletteBenchOS()
	ref.UserConfig = m.UserConfig
	ref.OpenCommandPalette()
	ref.PaletteSettingItems = getSettingPaletteItems(ref)
	ref.rebuildPaletteItems()
	ref.paletteList.Query.Set(query)
	return ref.filteredPaletteItems()
}

func assertPaletteOrderEqual(t *testing.T, label string, got, want []CommandPaletteItem) {
	t.Helper()
	gs, ws := paletteRowSummary(got), paletteRowSummary(want)
	if len(gs) != len(ws) {
		t.Fatalf("%s: got %d rows, want %d", label, len(gs), len(ws))
	}
	for i := range gs {
		if gs[i] != ws[i] {
			t.Fatalf("%s: row %d = %q, want %q", label, i, gs[i], ws[i])
		}
	}
}

func TestOpenCommandPaletteLazySettingsParity(t *testing.T) {
	m := newPaletteBenchOS()
	m.OpenCommandPalette()
	if m.PaletteSettingItems != nil {
		t.Fatal("OpenCommandPalette eagerly built setting items")
	}

	assertPaletteOrderEqual(t, "empty", m.filteredPaletteItems(), eagerFilteredPalette(m, ""))
	if m.PaletteSettingItems != nil {
		t.Fatal("empty query triggered setting items build")
	}

	for _, q := range []string{"#split", "@working", ":new-window", "?help"} {
		m.paletteList.Query.Set(q)
		assertPaletteOrderEqual(t, "prefix "+q, m.filteredPaletteItems(), eagerFilteredPalette(m, q))
		if m.PaletteSettingItems != nil {
			t.Fatalf("query %q triggered setting items build", q)
		}
	}

	m.paletteList.Query.Set("pane background")
	got := m.filteredPaletteItems()
	if m.PaletteSettingItems == nil {
		t.Fatal("pasted setting query did not load setting items")
	}
	assertPaletteOrderEqual(t, "paste pane background", got, eagerFilteredPalette(m, "pane background"))
	if len(got) == 0 || !got[0].Setting || got[0].Name != "Pane background" {
		t.Fatalf("expected Pane background first, got %+v", got[:min(len(got), 3)])
	}

	m.paletteList.Query.Set("")
	assertPaletteOrderEqual(t, "cleared to empty", m.filteredPaletteItems(), eagerFilteredPalette(m, ""))
	for _, q := range []string{"split", "border style", "theme", "#split", "scrollback"} {
		m.paletteList.Query.Set(q)
		assertPaletteOrderEqual(t, "after clear "+q, m.filteredPaletteItems(), eagerFilteredPalette(m, q))
	}

	if m.UserConfig.Hosts == nil {
		m.UserConfig.Hosts = map[string]config.HostConfig{}
	}
	m.UserConfig.Hosts["box-live-edit"] = config.HostConfig{}
	m.CloseCommandPalette()
	m.OpenCommandPalette()
	m.paletteList.Query.Set("box-live-edit")
	gotHost := m.filteredPaletteItems()
	foundHost := false
	for _, it := range gotHost {
		if it.Setting && it.Name == "box-live-edit" {
			foundHost = true
			break
		}
	}
	if !foundHost {
		t.Fatal("in-place UserConfig.Hosts edit was not visible after reopening palette")
	}
}

func TestGroupPaletteItemsDoesNotAliasInput(t *testing.T) {
	src := []CommandPaletteItem{{Name: "open", Category: "Window"}}
	got := groupPaletteItems(src)
	if len(got) != 1 || got[0].Name != "open" {
		t.Fatalf("got %+v, want [open]", got)
	}
	got[0].Name = "edit"
	if src[0].Name != "open" {
		t.Fatalf("mutating grouped output mutated source: got %q, want open", src[0].Name)
	}
}

func TestCommandPaletteRankingOrderPreservesUngroupedTies(t *testing.T) {
	m := newPaletteBenchOS()
	m.UserConfig.Keybindings.Command = append(m.UserConfig.Keybindings.Command, config.CommandBinding{
		Key:         "prefix+x",
		Type:        config.CommandTypeShell,
		Command:     "echo custom",
		Description: "Run task build",
	})
	m.UserConfig.Tasks.Watch = append(m.UserConfig.Tasks.Watch, config.WatchTask{
		Name: "build",
		Cmd:  "echo watch",
	})
	m.OpenCommandPalette()
	m.paletteList.Query.Set("Run task build")
	got := m.filteredPaletteItems()
	if len(got) < 2 {
		t.Fatalf("expected at least 2 matches, got %d", len(got))
	}
	if got[0].Category == "Session" {
		t.Fatalf("custom command lost tie to watch task: first=%+v second=%+v", got[0], got[1])
	}
	if got[0].Name != "Run task build" {
		t.Fatalf("first match = %q, want Run task build", got[0].Name)
	}

	m2 := newPaletteBenchOS()
	m2.OpenCommandPalette()
	m2.paletteList.Query.Set("w")
	wItems := m2.filteredPaletteItems()
	regionIdx, recIdx := -1, -1
	for i, it := range wItems {
		if regionIdx == -1 && it.Bind == "capture_region" {
			regionIdx = i
		}
		if recIdx == -1 && it.Bind == "toggle_recording" {
			recIdx = i
		}
	}
	if regionIdx >= 0 && recIdx >= 0 && recIdx < regionIdx {
		t.Fatalf("query w placed toggle_recording (%d) ahead of capture_region (%d)", recIdx, regionIdx)
	}
}
