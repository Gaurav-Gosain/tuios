package token

import "testing"

func FuzzParseHex(f *testing.F) {
	for _, s := range []string{"#1a1b26", "#fff", "#", "", "#12345g", "#ABCDEF"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, ok := ParseHex(s)
		if !ok {
			return
		}
		if len(s) == 7 {
			back, ok2 := ParseHex(c.String())
			if !ok2 || back != c {
				t.Fatalf("%q parsed to %v, which round trips to %v", s, c, back)
			}
		}
	})
}

// FuzzFit derives and fits any seeds at every depth. Text clears its floor
// wherever black or white would, 256 fills are palette entries, and 16-colour
// fills are the terminal's own.
func FuzzFit(f *testing.F) {
	f.Add(uint32(0x1a1b26), uint32(0xc0caf5), uint32(0x7aa2f7), true)
	f.Add(uint32(0xffffff), uint32(0x000000), uint32(0xffff00), false)
	f.Add(uint32(0x777777), uint32(0x787878), uint32(0x767676), true)
	f.Fuzz(func(t *testing.T, ground, ink, accent uint32, withInk bool) {
		rgb := func(v uint32) RGB { return RGB{uint8(v >> 16), uint8(v >> 8), uint8(v)} }
		s := Seeds{Ground: rgb(ground), Accent: rgb(accent)}
		if withInk {
			s.Ink = rgb(ink)
		}
		tm := MustDerive(s)
		for _, d := range []Depth{TrueColor, Color256, Color16, NoColor} {
			fit := tm.Fit(d)
			for g := range nGround {
				for st := range State(nState) {
					fill := fit.Fill(g, st)
					switch d {
					case TrueColor:
						if fill.Bg.Kind() != KindRGB {
							t.Fatalf("truecolor fill %v", fill.Bg)
						}
					case Color256:
						if fill.Bg.Kind() != KindIndexed {
							t.Fatalf("256 fill %v", fill.Bg)
						}
					default:
						if fill.Bg != Default {
							t.Fatalf("16 fill %v", fill.Bg)
						}
						continue
					}
					if st&Disabled != 0 {
						continue
					}
					bg := fit.Shown(fill.Bg)
					in := fit.Ink(g, st)
					checkFloor(t, d.String()+" fg", fit, in.Fg.Color, bg, floorFg)
					checkFloor(t, d.String()+" muted", fit, in.Muted.Color, bg, floorMuted)
					checkFloor(t, d.String()+" accent", fit, fit.Family(Accent, g, st).Text.Color, bg, floorText)
				}
			}
		}
	})
}
