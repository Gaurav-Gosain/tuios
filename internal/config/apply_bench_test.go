package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func BenchmarkApplyOptionFields(b *testing.B) {
	cfg := DefaultConfig()
	seed := DefaultSettings()

	b.Run("default-config", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := seed
			applyOptionFields(cfg, &s)
		}
	})

	empty := &UserConfig{}
	b.Run("empty-config", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := seed
			applyOptionFields(empty, &s)
		}
	})
}

func BenchmarkApplyAppearanceConfig(b *testing.B) {
	cfg := DefaultConfig()
	seed := DefaultSettings()

	b.Run("default-config", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := seed
			ApplyAppearanceConfig(cfg, &s)
		}
	})

	custom := DefaultConfig()
	custom.Appearance.BorderStyle = "double"
	custom.Appearance.DockbarPosition = "bottom"
	custom.Appearance.Gap = 2
	custom.Appearance.DimUnfocused = 25
	custom.Appearance.PaneBackground = "#1e1e2e"
	b.Run("custom-config", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := seed
			ApplyAppearanceConfig(custom, &s)
		}
	})

	b.Run("lookup-option-control", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, ok := LookupOption("appearance.border_style"); !ok {
				b.Fatal("missing option")
			}
		}
	})
}

func TestColdStartupApplyTiming(t *testing.T) {
	if os.Getenv("TUIOS_BENCH_COLD") == "" {
		t.Skip("set TUIOS_BENCH_COLD=1 to run cold-process startup timing")
	}
	if optionSpecsDecoded.Load() {
		t.Fatal("option specs already decoded before cold startup measurement")
	}
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	sample := []byte("[appearance]\ntheme = \"\"\nborder_style = \"rounded\"\ndockbar_position = \"top\"\nscrollback_lines = 10000\n\n[appearance.sidebar]\nenabled = true\nposition = \"right\"\n")
	if err := os.WriteFile(cfgPath, sample, 0o600); err != nil {
		t.Fatal(err)
	}
	SetConfigOverride(cfgPath)
	t.Cleanup(func() { SetConfigOverride("") })

	var m0, m1, m2, m3 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)

	t0 := time.Now()
	cfg, err := LoadUserConfig()
	t1 := time.Now()
	runtime.ReadMemStats(&m1)
	if err != nil {
		t.Fatal(err)
	}

	seed := DefaultSettings()
	t2 := time.Now()
	_ = ResolveFrom(seed, cfg, Overrides{})
	t3 := time.Now()
	runtime.ReadMemStats(&m2)

	t4 := time.Now()
	_ = NewKeybindRegistry(cfg)
	t5 := time.Now()
	runtime.ReadMemStats(&m3)

	fmt.Printf("COLD load_ns=%d load_bytes=%d resolve_ns=%d resolve_bytes=%d resolve_mallocs=%d keybinds_ns=%d total_ns=%d total_bytes=%d specs_decoded=%v\n",
		t1.Sub(t0).Nanoseconds(), m1.TotalAlloc-m0.TotalAlloc,
		t3.Sub(t2).Nanoseconds(), m2.TotalAlloc-m1.TotalAlloc, m2.Mallocs-m1.Mallocs,
		t5.Sub(t4).Nanoseconds(),
		t5.Sub(t0).Nanoseconds(), m3.TotalAlloc-m0.TotalAlloc,
		optionSpecsDecoded.Load(),
	)
}
