package loom

import (
	"image/color"
	"strings"
	"testing"

	"tuios.dev/tml"
)

func TestAppRowKeepsAButtonAndASwitchOnOneLine(t *testing.T) {
	doc, err := tml.ParseXML([]byte(`<tml id="tuios-app" version="1"><col><row gap="2"><button kind="primary">+1 Cup</button><toggle name="open" label="Open now" value="true"/></row></col></tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	rgb := func(r, g, b uint8) color.Color { return color.RGBA{R: r, G: g, B: b, A: 255} }
	pal := NewPalette(TrueColor, map[string]color.Color{"panel": rgb(251, 246, 236), "fg": rgb(47, 39, 25), "accent": rgb(229, 72, 58), RolePill: rgb(255, 255, 255)}).Exact()
	s, err := New(doc, &Options{Palette: pal})
	if err != nil {
		t.Fatal(err)
	}
	b := s.Render(60, 24).Cells()
	var text strings.Builder
	seen := false
	for x := range 60 {
		c := b.At(x, 0)
		text.WriteRune(rune(max(c.Rune, ' ')))
		if c.Rune == '+' {
			seen = true
			if fg := b.Tab.StyleOf(c.Style).Fg; fg != pal.cell(RolePill) {
				t.Errorf("the words on the button are %x", fg)
			}
		}
	}
	if s := text.String(); !seen || !strings.Contains(s, "Open now") {
		t.Fatalf("not on one line: %q", s)
	}
}
