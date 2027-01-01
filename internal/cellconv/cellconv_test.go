package cellconv

import (
	"image/color"
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
)

func TestAppendLinePreservesSmallClusterIDs(t *testing.T) {
	var r Renderer
	tab := cell.NewTable()
	row := []cell.Cell{{Width: 1, Rune: 'A'}, {Width: 1, Rune: tab.Cluster("e\u0301"), Flags: cell.FlagCluster}, {Width: 2, Rune: '界'}, {}, {Width: 1, Rune: '!'}}
	if got := string(r.AppendLine(nil, tab, row)); got != "Ae\u0301界!" {
		t.Fatalf("got %q", got)
	}
}

func randomStyle(rng *rand.Rand) uv.Style {
	pick := func() color.Color {
		switch rng.Intn(5) {
		case 0:
			return nil
		case 1:
			return ansi.BasicColor(rng.Intn(16))
		case 2:
			return ansi.IndexedColor(rng.Intn(256))
		default:
			return ansi.RGBColor{R: uint8(rng.Intn(256)), G: uint8(rng.Intn(256)), B: uint8(rng.Intn(256))}
		}
	}
	var s uv.Style
	if rng.Intn(3) > 0 {
		s.Fg = pick()
	}
	if rng.Intn(3) > 0 {
		s.Bg = pick()
	}
	if rng.Intn(6) == 0 {
		s.UnderlineColor = pick()
	}
	if rng.Intn(4) == 0 {
		s.Underline = uv.Underline(rng.Intn(6))
	}
	if rng.Intn(3) == 0 {
		s.Attrs = uint8(rng.Intn(256))
	}
	return s
}

func toCell(s *uv.Style) cell.Style {
	return cell.Style{
		Fg: Color(s.Fg), Bg: Color(s.Bg), Ul: Color(s.UnderlineColor),
		Attrs: cell.Attr(s.Attrs), Underline: cell.Underline(s.Underline),
	}
}

func rgbaTie(a, b color.Color) bool {
	if a == nil || b == nil || Color(a) == Color(b) {
		return false
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

// TestStyleDiffMatchesUltraviolet holds StyleDiff to Ultraviolet's bytes over
// random pairs of styles.
func TestStyleDiffMatchesUltraviolet(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for round := range 5000 {
		a, b := randomStyle(rng), randomStyle(rng)
		if rgbaTie(a.Fg, b.Fg) || rgbaTie(a.Bg, b.Bg) || rgbaTie(a.UnderlineColor, b.UnderlineColor) {
			continue
		}
		ca, cb := toCell(&a), toCell(&b)
		if got, want := StyleDiff(&ca, &cb), uv.StyleDiff(&a, &b); got != want {
			t.Fatalf("round %d: %+v to %+v: got %q, want %q", round, a, b, got, want)
		}
	}
}

// TestAppendStyleDiffAllocatesNothing verifies that AppendStyleDiff writes
// directly into dst without allocating across colors and attributes.
func TestAppendStyleDiffAllocatesNothing(t *testing.T) {
	a := cell.Style{
		Fg:        cell.RGB(20, 40, 60),
		Bg:        cell.Index(236),
		Ul:        cell.ANSI(3),
		Attrs:     cell.Bold | cell.Italic | cell.Blink,
		Underline: cell.SingleUnderline,
	}
	b := cell.Style{
		Fg:        cell.Index(150),
		Bg:        cell.RGB(10, 20, 30),
		Ul:        cell.RGB(255, 128, 0),
		Attrs:     cell.Faint | cell.Reverse | cell.Strikethrough,
		Underline: cell.CurlyUnderline,
	}
	buf := make([]byte, 0, 128)
	if got := testing.AllocsPerRun(100, func() {
		buf = AppendStyleDiff(buf[:0], &a, &b)
		buf = AppendStyleDiff(buf[:0], &b, &a)
	}); got > 0 {
		t.Fatalf("AppendStyleDiff allocates %.1f times, want 0", got)
	}
}

func BenchmarkRendererAppendLine(b *testing.B) {
	var r Renderer
	tab := cell.NewTable()
	row := make([]cell.Cell, 200)
	for i := range row {
		st := tab.Style(cell.Style{
			Fg:    cell.RGB(uint8((i*7)%256), uint8((i*13)%256), uint8((i*29)%256)),
			Bg:    cell.RGB(uint8((i*3)%256), uint8((i*5)%256), uint8((i*11)%256)),
			Attrs: cell.Attr(i & 3),
		})
		row[i] = cell.Cell{Width: 1, Rune: uint32('a' + i%26), Style: st}
	}
	out := make([]byte, 0, 8192)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		out = r.AppendLine(out[:0], tab, row)
	}
}

func TestAppendLineReopensStyleAndLinkAfterBlank(t *testing.T) {
	var r Renderer
	tab := cell.NewTable()
	s := cell.Style{Attrs: cell.Bold}
	id := tab.Link("file:///tmp/a", "1")
	linked := tab.Style(cell.Style{Attrs: s.Attrs, Link: id})
	c := cell.Cell{Width: 1, Rune: 'x', Style: linked}
	row := []cell.Cell{c, c, {Width: 1, Rune: ' '}, c}
	start := StyleDiff(&cell.Style{}, &s) + ansi.SetHyperlink("file:///tmp/a", "id=1")
	got := string(r.AppendLine(nil, tab, row))
	want := start + "xx" + ansi.ResetStyle + resetHyperlink + " " + start + "x" + resetHyperlink + ansi.ResetStyle
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
