package vt

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"
)

func placeholderPalette() (pal [16]color.Color) {
	for i := range pal {
		pal[i] = color.RGBA{R: 0x89, G: 0xb4, B: 0xe0 + uint8(i), A: 0xff}
	}
	return pal
}

func TestPlaceholderIDSurvivesATheme(t *testing.T) {
	for _, themed := range []bool{false, true} {
		for _, id := range []uint32{1, 5, 15, 16, 41} {
			t.Run(fmt.Sprintf("theme=%v/id=%d", themed, id), func(t *testing.T) {
				e := New(20, 4)
				defer func() { _ = e.Close() }()
				if themed {
					e.SetThemeColors(color.White, color.Black, color.White, placeholderPalette())
				}
				e.SetKittyPlaceholderMode(KittyPlaceholdersKeep)
				var got uint32
				e.SetKittyImageIDTranslator(func(guest uint32) (uint32, bool) { got = guest; return guest, true })
				fmt.Fprintf(e, "\x1b[38;5;%d;58;5;3m%c%c%c", id, kitty.Placeholder, kitty.Diacritic(0), kitty.Diacritic(0))
				c := e.CellAt(0, 0)
				if got != id {
					t.Errorf("translator got %#x, want %d", got, id)
				}
				if p := kittyPlaceholderColour(c.Style.UnderlineColor); p != 3 {
					t.Errorf("placement %#x, want 3", p)
				}
			})
		}
	}
}

func TestPlaceholderPen(t *testing.T) {
	const mark = "\U0010eeee\u0305\u0305"
	check := func(seq string, want uint32) {
		t.Helper()
		e := New(20, 4)
		defer func() { _ = e.Close() }()
		e.SetKittyPlaceholderMode(KittyPlaceholdersKeep)
		e.SetThemeColors(color.White, color.Black, color.White, placeholderPalette())
		var got uint32
		called := false
		e.SetKittyImageIDTranslator(func(id uint32) (uint32, bool) { got = id; called = true; return id, true })
		fmt.Fprint(e, "\x1b[35m\x1b["+seq+mark)
		_ = e.CellAt(0, 0)
		if !called || got != want {
			t.Errorf("%q: got %#x (called %v), want %#x", seq, got, called, want)
		}
	}
	for i := range 8 {
		check(fmt.Sprintf("%dm", 30+i), uint32(i))
		check(fmt.Sprintf("%dm", 90+i), uint32(8+i))
	}
	check("38:5:6m", 6)
	check("38;2;1;2;3m", 0x010203)
	check("1;38;2;1;2;3m", 0x010203)
	check("38;5;41m", 41)
	check("36m\x1b7\x1b[0m\x1b8", 6)
}

func TestPlaceholderThemeChange(t *testing.T) {
	e := New(20, 4)
	defer func() { _ = e.Close() }()
	e.SetKittyPlaceholderMode(KittyPlaceholdersKeep)
	pal := placeholderPalette()
	e.SetThemeColors(color.White, color.Black, color.White, pal)
	fmt.Fprint(e, "\x1b[35;58;5;3m")
	pal[5] = color.White
	e.SetThemeColors(color.White, color.Black, color.White, pal)
	fmt.Fprintf(e, "%c%c%c%cX", kitty.Placeholder, kitty.Diacritic(0), kitty.Diacritic(0), kitty.Diacritic(2))
	check := func() {
		t.Helper()
		c := e.CellAt(0, 0)
		if id, ok := kittyPlaceholderID(c.Content, c.Style.Fg); !ok || id != 0x02000005 || kittyPlaceholderColour(c.Style.UnderlineColor) != 3 {
			t.Fatalf("placeholder after theme change: %#v", c)
		}
	}
	check()
	text := e.CellAt(1, 0)
	if (text.Style.Fg != pal[5] && text.Style.Fg != placeholderPalette()[5]) || text.Style.UnderlineColor != pal[3] {
		t.Errorf("text lost its theme: %#v", text)
	}
	e.SetThemeColors(color.White, color.Black, color.White, placeholderPalette())
	check()
	e.Resize(24, 5)
	check()
}

func TestPlaceholderPenReset(t *testing.T) {
	for _, reset := range []string{"39;59", "0", ""} {
		e := New(20, 4)
		e.SetKittyPlaceholderMode(KittyPlaceholdersKeep)
		e.SetThemeColors(color.White, color.Black, color.White, placeholderPalette())
		fmt.Fprintf(e, "\x1b[35;58;5;3m\x1b[%sm%c", reset, kitty.Placeholder)
		c := e.CellAt(0, 0)
		if c.Style.Fg != nil || c.Style.UnderlineColor != nil {
			t.Errorf("reset %q: %#v", reset, c.Style)
		}
		_ = e.Close()
	}
}
