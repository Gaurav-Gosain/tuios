package theme

import (
	"math"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
)

func relLum(c s.Color) float64 {
	lin := func(v uint8) float64 {
		x := float64(v) / 255.0
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(fg, bg s.Color) float64 {
	l1, l2 := relLum(fg), relLum(bg)
	if l2 > l1 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestDarkTokensMatchTheIrisDrawing(t *testing.T) {
	_, d := Palettes(DefaultHue)
	for name, c := range map[string]struct {
		got  [3]uint8
		want [3]uint8
	}{
		"base":         {[3]uint8{d.Base.R, d.Base.G, d.Base.B}, [3]uint8{0x16, 0x15, 0x21}},
		"sidebar":      {[3]uint8{d.SidebarBg.R, d.SidebarBg.G, d.SidebarBg.B}, [3]uint8{0x1d, 0x1c, 0x2c}},
		"pane":         {[3]uint8{d.Pane.R, d.Pane.G, d.Pane.B}, [3]uint8{0x1e, 0x1e, 0x2d}},
		"paneHdrFocus": {[3]uint8{d.PaneHdrFocus.R, d.PaneHdrFocus.G, d.PaneHdrFocus.B}, [3]uint8{0x30, 0x2b, 0x45}},
		"accent":       {[3]uint8{d.Accent.R, d.Accent.G, d.Accent.B}, [3]uint8{0xc2, 0xac, 0xff}},
	} {
		for i := range 3 {
			if diff := int(c.got[i]) - int(c.want[i]); diff < -12 || diff > 12 {
				t.Errorf("%s: got #%02x%02x%02x, want near #%02x%02x%02x",
					name, c.got[0], c.got[1], c.got[2], c.want[0], c.want[1], c.want[2])
				break
			}
		}
	}
}

func composite(fg, bg s.Color) s.Color {
	a := float64(fg.A) / 255.0
	blend := func(f, b uint8) uint8 {
		return uint8(math.Round(a*float64(f) + (1-a)*float64(b)))
	}
	return s.RGB(blend(fg.R, bg.R), blend(fg.G, bg.G), blend(fg.B, bg.B))
}

func TestAllTextTokensMeetWCAGContrast(t *testing.T) {
	light, dark := Palettes(DefaultHue)
	for mode, p := range map[string]Palette{"dark": dark, "light": light} {
		surfaces := map[string]s.Color{
			"Base":         p.Base,
			"SidebarBg":    p.SidebarBg,
			"Pane":         p.Pane,
			"PaneHdr":      p.PaneHdr,
			"PaneHdrFocus": p.PaneHdrFocus,
			"SessionCard":  p.SessionCard,
			"NavActive":    p.NavActive,
			"AskCard":      p.AskCard,
			"Well":         p.Well,
		}
		texts := map[string]s.Color{
			"Text":       p.Text,
			"Text2":      p.Text2,
			"Text3":      p.Text3,
			"Text4":      p.Text4,
			"AccentText": p.AccentText,
			"Need":       p.Need,
			"Ok":         p.Ok,
			"Err":        p.Err,
		}
		for sname, bg := range surfaces {
			for tname, fg := range texts {
				if ratio := contrastRatio(fg, bg); ratio < 4.5 {
					t.Errorf("%s: %s (#%02x%02x%02x) on %s (#%02x%02x%02x) contrast %.2f:1 < 4.5:1",
						mode, tname, fg.R, fg.G, fg.B, sname, bg.R, bg.G, bg.B, ratio)
				}
			}
		}
		badges := []struct {
			name string
			fg   s.Color
			bg   s.Color
		}{
			{"AccentInk on Accent", p.AccentInk, p.Accent},
			{"Need on NeedSoft/SidebarBg", p.Need, composite(p.NeedSoft, p.SidebarBg)},
			{"Need on NeedSoft/Pane", p.Need, composite(p.NeedSoft, p.Pane)},
			{"AccentText on AccentSoft/Pane", p.AccentText, composite(p.AccentSoft, p.Pane)},
			{"AccentText on AccentSoft/SidebarBg", p.AccentText, composite(p.AccentSoft, p.SidebarBg)},
			{"Ok on OkSoft/Pane", p.Ok, composite(p.OkSoft, p.Pane)},
			{"Err on ErrSoft/Pane", p.Err, composite(p.ErrSoft, p.Pane)},
			{"Text2 on Fill/SidebarBg", p.Text2, composite(p.Fill, p.SidebarBg)},
			{"Text2 on Fill2/Pane", p.Text2, composite(p.Fill2, p.Pane)},
			{"Text3 on Fill/SidebarBg", p.Text3, composite(p.Fill, p.SidebarBg)},
			{"Text3 on Fill2/SidebarBg", p.Text3, composite(p.Fill2, p.SidebarBg)},
		}
		for _, b := range badges {
			if ratio := contrastRatio(b.fg, b.bg); ratio < 4.5 {
				t.Errorf("%s: %s contrast %.2f:1 < 4.5:1", mode, b.name, ratio)
			}
		}
	}
}

func TestHueOfFollowsTheBackground(t *testing.T) {
	_, d := Palettes(DefaultHue)
	if h, ok := HueOf(d.Base); !ok || h < 280 || h > 290 {
		t.Fatalf("hue of base %v %v", h, ok)
	}
	_, d2 := Palettes(150)
	if h, ok := HueOf(d2.Base); !ok || h < 145 || h > 155 {
		t.Fatalf("hue of a green base %v %v", h, ok)
	}
}
