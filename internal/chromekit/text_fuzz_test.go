//go:build !nolipgloss

package chromekit

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// FuzzColorMatchesLipgloss holds Color to lipgloss.Color, which it copies so
// the daemon can read colours without lipgloss. Same input, same colour, same
// type.
func FuzzColorMatchesLipgloss(f *testing.F) {
	for _, s := range []string{"", "#", "#fff", "#FFF", "#ff5f57", "#7DCFFF", "#12345", "#gggggg",
		"0", "7", "15", "16", "255", "256", "-3", "-300", "16777215", "99999999", "x", " 1", "#abc "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, want := Color(s), lipgloss.Color(s)
		if got != want {
			t.Fatalf("Color(%q) = %T %v, lipgloss.Color gives %T %v", s, got, got, want, want)
		}
	})
}

// FuzzWidthMatchesLipgloss holds Width to lipgloss.Width.
func FuzzWidthMatchesLipgloss(f *testing.F) {
	for _, s := range []string{"", "abc", "a\nbcd", "\x1b[31mred\x1b[m", "\xe6\x97\xa5\xe6\x9c\xac", "e\xcc\x81", "\t", "a\r\nb"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := Width(s), lipgloss.Width(s); got != want {
			t.Fatalf("Width(%q) = %d, lipgloss.Width gives %d", s, got, want)
		}
	})
}

// FuzzFillMatchesLipgloss holds Fill to the lipgloss form it replaced: s, then
// the padding rendered by a style with only a background.
func FuzzFillMatchesLipgloss(f *testing.F) {
	f.Add("abc", 10, uint8(0), uint8(0), uint8(0), uint8(0))
	f.Add("abc", 10, uint8(1), uint8(0), uint8(0), uint8(0))
	f.Add("\x1b[1mbold\x1b[m", 12, uint8(2), uint8(4), uint8(0), uint8(0))
	f.Add("x", 5, uint8(3), uint8(200), uint8(0), uint8(0))
	f.Add("x", 5, uint8(4), uint8(10), uint8(20), uint8(30))
	f.Add("long text", 3, uint8(4), uint8(1), uint8(2), uint8(3))
	f.Add("a\nbb", 6, uint8(4), uint8(1), uint8(2), uint8(3))
	f.Fuzz(func(t *testing.T, s string, width int, kind, r, g, b uint8) {
		width %= 512
		var bg color.Color
		switch kind % 6 {
		case 1:
			bg = NoColor
		case 2:
			bg = ansi.BasicColor(r % 16)
		case 3:
			bg = ansi.IndexedColor(r)
		case 4:
			bg = color.RGBA{R: r, G: g, B: b, A: 0xff}
		case 5:
			bg = lipgloss.NoColor{}
		}
		want := s
		if w := lipgloss.Width(s); w < width {
			want = s + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", width-w))
		}
		if got := Fill(s, width, bg); got != want {
			t.Fatalf("Fill(%q, %d, %T %v) = %q, lipgloss gives %q", s, width, bg, bg, got, want)
		}
	})
}

// TestBordersMatchLipgloss holds the border styles to the lipgloss ones they
// copy.
func TestBordersMatchLipgloss(t *testing.T) {
	for _, c := range []struct {
		name string
		got  Border
		want lipgloss.Border
	}{
		{"normal", NormalBorder(), lipgloss.NormalBorder()},
		{"rounded", RoundedBorder(), lipgloss.RoundedBorder()},
		{"block", BlockBorder(), lipgloss.BlockBorder()},
		{"outer-half-block", OuterHalfBlockBorder(), lipgloss.OuterHalfBlockBorder()},
		{"inner-half-block", InnerHalfBlockBorder(), lipgloss.InnerHalfBlockBorder()},
		{"thick", ThickBorder(), lipgloss.ThickBorder()},
		{"double", DoubleBorder(), lipgloss.DoubleBorder()},
		{"hidden", HiddenBorder(), lipgloss.HiddenBorder()},
		{"ascii", ASCIIBorder(), lipgloss.ASCIIBorder()},
	} {
		if lipgloss.Border(c.got) != c.want {
			t.Errorf("%s border = %+v, lipgloss draws %+v", c.name, c.got, c.want)
		}
	}
}
