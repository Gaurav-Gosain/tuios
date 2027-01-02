package overlay

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestOverlayTextMatchesLipglossByteForByte(t *testing.T) {
	colors := []color.Color{
		nil,
		lipgloss.NoColor{},
		ansi.BasicColor(1),
		ansi.BasicColor(9),
		ansi.IndexedColor(42),
		ansi.IndexedColor(200),
		color.RGBA{R: 30, G: 30, B: 46, A: 255},
		color.RGBA{R: 205, G: 214, B: 244, A: 255},
	}
	texts := []string{
		"",
		" ",
		"hello world",
		"│",
		"─",
		"日本語",
		"a\tb",
		"line1\nline2",
		"\x1b[31mred\x1b[0m",
	}
	for _, bg := range colors {
		for _, fg := range colors {
			for _, text := range texts {
				if got, want := Text(bg, fg, text), ColorStyle(bg, fg).Render(text); got != want {
					t.Fatalf("Text(%T,%T,%q): got %q, want %q", bg, fg, text, got, want)
				}
				for _, bold := range []bool{false, true} {
					if got, want := BoldText(bg, fg, bold, text), BoldStyle(bg, fg, bold).Render(text); got != want {
						t.Fatalf("BoldText(%T,%T,%v,%q): got %q, want %q", bg, fg, bold, text, got, want)
					}
				}
				if got, want := PlainText(bg, text), Style(bg).Render(text); got != want {
					t.Fatalf("PlainText(%T,%q): got %q, want %q", bg, text, got, want)
				}
				if got, want := ItalicText(bg, fg, text), ColorStyle(bg, fg).Italic(true).Render(text); got != want {
					t.Fatalf("ItalicText(%T,%T,%q): got %q, want %q", bg, fg, text, got, want)
				}
				if got, want := FaintText(bg, fg, text), ColorStyle(bg, fg).Faint(true).Render(text); got != want {
					t.Fatalf("FaintText(%T,%T,%q): got %q, want %q", bg, fg, text, got, want)
				}
			}
		}
	}
}
