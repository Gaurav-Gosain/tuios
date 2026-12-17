package loom

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/image/font/sfnt"
	"tuios.dev/shot"
	"tuios.dev/ui/token"
)

// TestFrames renders every golden case to PNG through tuios.dev/shot for a
// person to review, at the four depths. It runs only when LOOM_FRAMES names
// a folder for the files. LOOM_FONT_DIR and LOOM_FONT (the regular file;
// the bold file has Bold for Regular) pick the font, JetBrainsMono Nerd
// Font Mono by default. A rune the font's own cmap lacks fails the test, so
// no frame falls back to shot's built-in face.
func TestFrames(t *testing.T) {
	out, regular, bold, face := frameFont(t)
	cases := append(loadCases(t, "testdata/examples-golden"), loadCases(t, "testdata/components")...)
	for _, c := range cases {
		if c.name == "text-wide" {
			continue
		}
		for _, d := range Depths() {
			buf := c.render(t, d)
			grid := toGrid(buf)
			if miss := cmapMissing(face, grid); len(miss) > 0 {
				t.Errorf("%s at %s: the font has no glyph for %q", c.name, d, string(miss))
				continue
			}
			f := shot.BuildFrame(shot.FrameSpec{
				Frame: "window", Title: c.name + " · " + d.String(), Padding: 24, Radius: 10, Shadow: true, Scale: 1,
				Font: shot.Font{Data: regular}, BoldFont: shot.Font{Data: bold}, Controls: "macos",
			}, shot.FrameInputs{Palette: shotPalette, Accents: []shot.Color{rgb(0x6B50FF), rgb(0x00A4FF)}})
			png, err := shot.Render(shot.FormatPNG, grid, f)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(out, fmt.Sprintf("%s-%s.png", c.name, d))
			if err := os.WriteFile(path, png, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestThemeFrames renders the larger cases with ThemePalette in a light and a
// dark kit theme, at truecolor, 256 and 16 colours, into LOOM_FRAMES.
func TestThemeFrames(t *testing.T) {
	out, regular, bold, face := frameFont(t)
	hex := func(s ...string) []color.Color {
		o := make([]color.Color, len(s))
		for i, h := range s {
			o[i] = token.Hex(h)
		}
		return o
	}
	themes := []struct {
		name  string
		seeds token.Seeds
	}{
		{"light", token.Seeds{
			Ground: token.Hex("#eff1f5"), Ink: token.Hex("#4c4f69"), Accent: token.Hex("#1e66f5"),
			Success: token.Hex("#40a02b"), Warning: token.Hex("#df8e1d"), Danger: token.Hex("#d20f39"), Info: token.Hex("#209fb5"),
			ANSI: hex("#5c5f77", "#d20f39", "#40a02b", "#df8e1d", "#1e66f5", "#ea76cb", "#179299", "#acb0be",
				"#6c6f85", "#d20f39", "#40a02b", "#df8e1d", "#1e66f5", "#ea76cb", "#179299", "#bcc0cc"),
		}},
		{"tokyonight", token.Seeds{
			Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
			Success: token.Hex("#9ece6a"), Warning: token.Hex("#e0af68"), Danger: token.Hex("#f7768e"), Info: token.Hex("#7dcfff"),
			ANSI: hex("#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
				"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5"),
		}},
	}
	keep := map[string]bool{"test-run-100x30": true, "dashboard-66x18": true, "deploy": true, "button": true, "badge": true, "fields": true, "table": true, "chart-gallery": true}
	cases := append(loadCases(t, "testdata/examples-golden"), loadCases(t, "testdata/components")...)
	for _, th := range themes {
		theme, err := token.Derive(th.seeds)
		if err != nil {
			t.Fatal(err)
		}
		pal := &shot.Palette{FG: shotRGB(th.seeds.Ink), BG: shotRGB(th.seeds.Ground)}
		for i, c := range th.seeds.ANSI {
			pal.ANSI[i] = shotRGB(c)
		}
		for _, c := range cases {
			if !keep[c.name] {
				continue
			}
			for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16} {
				grid := toGridWith(c.renderWith(t, ThemePalette(theme.Fit(d), false)), pal)
				if miss := cmapMissing(face, grid); len(miss) > 0 {
					t.Errorf("%s: the font has no glyph for %q", c.name, string(miss))
					continue
				}
				f := shot.BuildFrame(shot.FrameSpec{
					Frame: "window", Title: c.name + " · " + th.name + " " + d.String(), Padding: 24, Radius: 10, Shadow: true, Scale: 1,
					Font: shot.Font{Data: regular}, BoldFont: shot.Font{Data: bold}, Controls: "macos",
				}, shot.FrameInputs{Palette: pal, Accents: []shot.Color{shotRGB(th.seeds.Accent), shotRGB(th.seeds.Info)}})
				png, err := shot.Render(shot.FormatPNG, grid, f)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(out, fmt.Sprintf("%s-%s-%s.png", c.name, th.name, d)), png, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func shotRGB(c color.Color) shot.Color {
	r := toRGBA(c)
	return rgb(uint32(r.R)<<16 | uint32(r.G)<<8 | uint32(r.B))
}

func frameFont(t *testing.T) (out string, regular, bold []byte, face *sfnt.Font) {
	t.Helper()
	out = os.Getenv("LOOM_FRAMES")
	if out == "" {
		t.Skip("set LOOM_FRAMES to a folder to render the frames")
	}
	dir := os.Getenv("LOOM_FONT_DIR")
	if dir == "" {
		dir = "/usr/share/fonts/TTF"
	}
	name := os.Getenv("LOOM_FONT")
	if name == "" {
		name = "JetBrainsMonoNerdFontMono-Regular.ttf"
	}
	regular, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Skipf("no font: %v", err)
	}
	boldName := name[:len(name)-len("Regular.ttf")] + "Bold.ttf"
	if filepath.Ext(name) == ".otf" {
		boldName = name[:len(name)-len("Regular.otf")] + "Bold.otf"
	}
	bold, err = os.ReadFile(filepath.Join(dir, boldName))
	if err != nil {
		t.Fatal(err)
	}
	face, err = sfnt.Parse(regular)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	return out, regular, bold, face
}

// TestMotionFrames renders each motion case at its steps to PNG, before and
// during the effect, at the four depths, as TestFrames does for the golden
// cases.
func TestMotionFrames(t *testing.T) {
	out, regular, bold, face := frameFont(t)
	t0 := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	for _, c := range motionCases {
		for _, d := range Depths() {
			now := t0
			s := motionSurface(t, c.name, d, &now, true)
			for i, st := range c.steps {
				now = t0.Add(st.at)
				if st.path != "" {
					if err := s.Set(st.path, st.value); err != nil {
						t.Fatal(err)
					}
				}
				grid := toGrid(s.Render(c.w, c.h))
				if miss := cmapMissing(face, grid); len(miss) > 0 {
					t.Fatalf("%s at %s: the font has no glyph for %q", c.name, d, string(miss))
				}
				f := shot.BuildFrame(shot.FrameSpec{
					Frame: "window", Title: fmt.Sprintf("%s · %s · %s", c.name, d, st.at), Padding: 24, Radius: 10, Shadow: true, Scale: 1,
					Font: shot.Font{Data: regular}, BoldFont: shot.Font{Data: bold}, Controls: "macos",
				}, shot.FrameInputs{Palette: shotPalette, Accents: []shot.Color{rgb(0x6B50FF), rgb(0x00A4FF)}})
				png, err := shot.Render(shot.FormatPNG, grid, f)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(out, fmt.Sprintf("motion-%s-%s-%d.png", c.name, d, i))
				if err := os.WriteFile(path, png, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

var shotPalette = &shot.Palette{
	FG: rgb(0xFFFAF1), BG: rgb(0x201F26),
	ANSI: [16]shot.Color{
		rgb(0x1D1F21), rgb(0xCC6666), rgb(0xB5BD68), rgb(0xF0C674), rgb(0x81A2BE), rgb(0xB294BB), rgb(0x8ABEB7), rgb(0xC5C8C6),
		rgb(0x666666), rgb(0xD54E53), rgb(0xB9CA4A), rgb(0xE7C547), rgb(0x7AA6DA), rgb(0xC397D8), rgb(0x70C0B1), rgb(0xEAEAEA),
	},
}

func toGrid(buf *Buffer) *shot.Grid { return toGridWith(buf, shotPalette) }

func toGridWith(buf *Buffer, pal *shot.Palette) *shot.Grid {
	g := shot.NewGrid(buf.Width(), buf.Height(), pal.FG, pal.BG)
	for y := 0; y < buf.Height(); y++ {
		for x := 0; x < buf.Width(); x++ {
			if c := buf.uvAt(x, y); c != nil {
				g.Cells[y][x] = shot.MakeCell(c.Content, c.Width, c.Style, c.Link, pal)
			}
		}
	}
	return g
}

func cmapMissing(f *sfnt.Font, g *shot.Grid) []rune {
	seen := map[rune]bool{}
	var miss []rune
	var b sfnt.Buffer
	for _, row := range g.Cells {
		for _, c := range row {
			for _, r := range c.Cluster {
				if r <= ' ' || seen[r] {
					continue
				}
				seen[r] = true
				if i, err := f.GlyphIndex(&b, r); err != nil || i == 0 {
					miss = append(miss, r)
				}
			}
		}
	}
	return miss
}
