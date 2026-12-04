package chromekit

import (
	"image/color"
	"testing"
)

func TestNoColorIsTheDefault(t *testing.T) {
	if !IsNoColor(NoColor) || !IsNoColor(nil) {
		t.Fatal("NoColor and nil must read as the default colour")
	}
	for _, c := range []color.Color{color.Black, color.RGBA{}, color.RGBA{A: 0xff}} {
		if IsNoColor(c) {
			t.Fatalf("%#v reads as the default colour; it is black", c)
		}
	}
	if got := Fill("ab", 4, NoColor); got != "ab  " {
		t.Fatalf("Fill with NoColor = %q, want plain spaces", got)
	}
}
