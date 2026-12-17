package tea

import (
	"flag"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// rich fills a w by h buffer with every attribute, underline kind and colour
// form Encode writes, wide characters and grapheme clusters, from a fixed seed.
func rich(b *cell.Buffer, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 7))
	colors := []cell.Color{0, cell.ANSI(1), cell.ANSI(9), cell.Index(200), cell.RGB(10, 20, 30), cell.RGB(255, 128, 0)}
	attrs := []cell.Attr{0, cell.Bold, cell.Faint, cell.Italic, cell.Reverse, cell.Strikethrough, cell.Bold | cell.Italic}
	unders := []cell.Underline{cell.NoUnderline, cell.SingleUnderline, cell.CurlyUnderline}
	texts := []string{"ab", "日本", "👩‍💻", "é", "x y", "─", "▁▂▃", " "}
	for y := range b.H {
		for x := 0; x < b.W; {
			st := b.Tab.Style(cell.Style{
				Fg:        colors[r.IntN(len(colors))],
				Bg:        colors[r.IntN(len(colors))],
				Attrs:     attrs[r.IntN(len(attrs))],
				Underline: unders[r.IntN(len(unders))],
			})
			x += max(b.SetString(x, y, texts[r.IntN(len(texts))], st), 1)
		}
	}
}

func TestEncodeGolden(t *testing.T) {
	b := cell.NewBuffer(40, 12, nil)
	rich(b, 1)
	got := Encode(nil, b)
	path := filepath.Join("testdata", "rich.golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("Encode differs from %s:\ngot  %q\nwant %q", path, got, want)
	}
}

// TestDrawMatchesEncode draws a run of frames that repaint everything, change
// a few cells, change nothing, resize and reset the table, and checks that the
// view is always the whole buffer encoded afresh.
func TestDrawMatchesEncode(t *testing.T) {
	h := NewHost(30, 8, theme())
	r := rand.New(rand.NewPCG(3, 4))
	now := time.Now()
	for i := range 300 {
		switch {
		case i == 100:
			h.Resize(25, 10)
		case i == 200:
			// The same ids now name other styles: the cells do not change,
			// but their encoding does.
			h.Frame.Buf.Tab.Reset()
			for c := range uint8(50) {
				h.Frame.Buf.Tab.Style(cell.Style{Fg: cell.RGB(c, 1, 2)})
			}
			h.Frame.Buf.TouchAll()
			h.Draw(now, func(*ui.Frame) {})
			if got, want := h.View().Content, string(Encode(nil, h.Frame.Buf)); got != want {
				t.Fatalf("after a table reset: view differs from Encode:\ngot  %q\nwant %q", got, want)
			}
		}
		seed := uint64(r.IntN(4))
		h.Draw(now, func(f *ui.Frame) {
			switch r.IntN(4) {
			case 0:
				rich(f.Buf, seed)
			case 1:
				f.Buf.SetString(r.IntN(f.Buf.W), r.IntN(f.Buf.H), string(rune('a'+r.IntN(26))), 0)
			case 2:
				f.Buf.TouchAll()
			}
		})
		want := string(Encode(nil, h.Frame.Buf))
		if got := h.View().Content; got != want {
			t.Fatalf("frame %d: view differs from Encode:\ngot  %q\nwant %q", i, got, want)
		}
	}
}

// BenchmarkDraw draws a 120 by 40 frame that repaints every row, as the
// gallery does, with four spinner cells that change on every third frame.
func BenchmarkDraw(b *testing.B) {
	h := NewHost(120, 40, theme())
	now := time.Now()
	frames := []string{"⠋", "⠙", "⠹", "⠸"}
	src := cell.NewBuffer(120, 40, h.Frame.Buf.Tab)
	rich(src, 1)
	var n int
	draw := func(f *ui.Frame) {
		copy(f.Buf.Cells, src.Cells)
		f.Buf.TouchAll()
		for i := range 4 {
			f.Buf.SetString(10+2*i, 20, frames[(n/3+i)%len(frames)], 0)
		}
	}
	h.Draw(now, draw)
	b.ReportAllocs()
	for b.Loop() {
		n++
		h.Draw(now, draw)
		_ = h.View()
	}
}
