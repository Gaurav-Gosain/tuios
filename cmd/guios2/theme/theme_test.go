package theme

import "testing"

func TestDarkTokensMatchTheDesign(t *testing.T) {
	_, d := Palettes(DefaultHue)
	for name, c := range map[string]struct {
		got  [3]uint8
		want [3]uint8
	}{
		"base":   {[3]uint8{d.Base.R, d.Base.G, d.Base.B}, [3]uint8{0x11, 0x10, 0x1a}},
		"pane":   {[3]uint8{d.Pane.R, d.Pane.G, d.Pane.B}, [3]uint8{0x19, 0x19, 0x25}},
		"accent": {[3]uint8{d.Accent.R, d.Accent.G, d.Accent.B}, [3]uint8{0xb8, 0xa1, 0xf5}},
	} {
		for i := range 3 {
			if diff := int(c.got[i]) - int(c.want[i]); diff < -2 || diff > 2 {
				t.Errorf("%s: got %x, want %x", name, c.got, c.want)
				break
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
