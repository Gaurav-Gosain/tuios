package token

import (
	"image/color"
	"testing"
)

// TestFromRampsKeepsColours: at truecolor every given ground, ink tier and
// state fill comes back as given, and at 256 colours each is a palette
// index.
func TestFromRampsKeepsColours(t *testing.T) {
	grounds := [nGround]RGB{Hex("#1e1e2e"), Hex("#181825"), Hex("#313244"), Hex("#45475a"), Hex("#3a3a4c")}
	r := Ramps{
		Ink: Hex("#cdd6f4"), Muted: Hex("#a6adc8"), Faint: Hex("#7f849c"),
		Accent: Hex("#cba6f7"), Success: Hex("#a6e3a1"),
		Selected: Hex("#3e3a55"), Focused: Hex("#4a4266"), Hover: Hex("#3a3b4e"),
	}
	for g := range nGround {
		r.Grounds[g] = grounds[g]
	}
	th, err := FromRamps(r)
	if err != nil {
		t.Fatal(err)
	}
	f := th.Fit(TrueColor)
	want := func(what string, got Color, c color.Color) {
		t.Helper()
		if got != Truecolor(RGBOf(c)) {
			t.Errorf("%s = %v, want %v", what, got, RGBOf(c))
		}
	}
	for g := range nGround {
		want("ground", f.Fill(g, 0).Bg, grounds[g])
		want("selected", f.Fill(g, Selected).Bg, r.Selected)
		want("focused", f.Fill(g, Selected|Focused).Bg, r.Focused)
		want("hover", f.Fill(g, Hover).Bg, r.Hover)
	}
	in := f.Ink(Surface, 0)
	want("ink", in.Fg.Color, r.Ink)
	want("muted", in.Muted.Color, r.Muted)
	want("faint", in.Faint.Color, r.Faint)
	f256 := th.Fit(Color256)
	if k := f256.Fill(Surface, Selected).Bg.Kind(); k != KindIndexed {
		t.Errorf("a 256-colour fill has kind %v", k)
	}
	if _, err := FromRamps(Ramps{}); err != ErrNoAccent {
		t.Errorf("err = %v, want ErrNoAccent", err)
	}
}
