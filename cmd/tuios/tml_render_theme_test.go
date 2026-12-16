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
