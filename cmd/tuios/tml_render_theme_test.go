package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestTMLRenderANSIFollowsALightTheme(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Cleanup(func() { _ = theme.Initialize("") })
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("COLORTERM", "truecolor")
	xdg.Reload()
	if err := os.MkdirAll(filepath.Join(home, "tuios"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[appearance]\ntheme = \"catppuccin_latte\"\n"
	if err := os.WriteFile(filepath.Join(home, "tuios", "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(t.TempDir(), "doc.tml")
	if err := os.WriteFile(doc, []byte(`<tml version="1"><col><text>plain words</text></col></tml>`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if err := runTMLRender(doc, tmlRenderOptions{width: 40, styled: true}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("render: %v\n%s", err, errOut.String())
	}
	at := strings.Index(out.String(), "plain")
	if at < 0 {
		t.Fatalf("the text is missing:\n%q", out.String())
	}
	fgs := regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)`).FindAllStringSubmatch(out.String()[:at], -1)
	if len(fgs) == 0 {
		t.Fatalf("the text has no truecolor ink:\n%q", out.String())
	}
	last := fgs[len(fgs)-1]
	r, _ := strconv.Atoi(last[1])
	g, _ := strconv.Atoi(last[2])
	b, _ := strconv.Atoi(last[3])
	if lum := (299*r + 587*g + 114*b) / 1000; lum > 128 {
		t.Fatalf("the ink is rgb(%d,%d,%d), too light to read on the theme's light ground", r, g, b)
	}
}

func TestRenderLeavesFirstStartAlone(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Cleanup(func() { _ = theme.Initialize("") })
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", t.TempDir())
	xdg.Reload()
	doc := strings.NewReader(`<tml version="1"><col><text>Hello</text></col></tml>`)
	var out, errors bytes.Buffer
	if err := runTMLRender("-", tmlRenderOptions{width: 40}, doc, &out, &errors); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "tuios", "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("expected no config file after render, got %v", err)
	}
}

func TestThemeExportLeavesFirstStartAlone(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", t.TempDir())
	xdg.Reload()
	if err := runThemeExport("", "tuios", false); err == nil || !strings.Contains(err.Error(), "sets no theme") {
		t.Fatalf("theme export: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "tuios", "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("expected no config file after export, got %v", err)
	}
}

func TestDiagramOptionsAndActionsLeaveFirstStartAlone(t *testing.T) {
	home := t.TempDir()
	t.Cleanup(xdg.Reload)
	t.Cleanup(func() { _ = theme.Initialize("") })
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CONFIG_DIRS", t.TempDir())
	xdg.Reload()
	path := filepath.Join(home, "tuios", "config.toml")
	if _, err := mermaidTheme(""); err != nil {
		t.Fatal(err)
	}
	if bg, err := mermaidBackground(""); err != nil || bg != "theme" {
		t.Fatalf("background %s, %v", bg, err)
	}
	rows, cfg, err := loadActions()
	if err != nil || cfg == nil || len(rows) != 0 {
		t.Fatalf("actions %v, %v", rows, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no config, got %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	src := `[mermaid]
background = "none"
[[actions]]
name = "another"
action = "new_window"
`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if bg, err := mermaidBackground(""); err != nil || bg != "none" {
		t.Fatalf("saved background %s, %v", bg, err)
	}
	rows, _, err = loadActions()
	if err != nil || len(rows) != 1 || rows[0].Name != "another" {
		t.Fatalf("saved actions %v, %v", rows, err)
	}
}
