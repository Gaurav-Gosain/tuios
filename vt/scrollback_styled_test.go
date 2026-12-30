package vt

import (
	"bytes"
	"fmt"
	"image/color"
	"math/rand"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt/vtgen"
)

func checkStyledRows(t *testing.T, sb *Scrollback, from, end int) {
	t.Helper()
	var want []string
	sb.eachRow(from, end, func(_ int, line uv.Line) bool {
		want = append(want, line.Render())
		return true
	})
	next := max(from, 0)
	sb.eachStyled(from, end, func(i int, row []byte) bool {
		if i != next {
			t.Fatalf("row %d came, want %d", i, next)
		}
		if w := want[i-max(from, 0)]; string(row) != w {
			t.Fatalf("row %d is\n %q\nwant\n %q", i, row, w)
		}
		next++
		return true
	})
	if got := next - max(from, 0); got != len(want) {
		t.Fatalf("read %d rows, want %d", got, len(want))
	}
}

func randomStyledRow(rng *rand.Rand, width int) uv.Line {
	colors := []color.Color{
		nil, nil, ansi.BasicColor(1), ansi.IndexedColor(1), ansi.BasicColor(9), ansi.IndexedColor(200),
		ansi.RGBColor{R: 1, G: 2, B: 3}, color.RGBA{R: 1, G: 2, B: 3, A: 255}, color.RGBA{R: 9, G: 8, B: 7, A: 128}, oddColor{7},
	}
	links := []uv.Link{{}, {}, {URL: "https://a.test"}, {URL: "https://a.test", Params: "id=1"}, {URL: "https://b.test"}, {Params: "id=2"}}
	texts := []string{" ", " ", "a", "b", "漢", "é", "e\xcc\x81", "🇬🇧", "", "\x00", "\xef\xbf\xbd"}
	line := make(uv.Line, 0, width)
	var style uv.Style
	var link uv.Link
	for len(line) < width {
		switch rng.Intn(4) {
		case 0:
			style = uv.Style{}
		case 1:
			style = uv.Style{Fg: colors[rng.Intn(len(colors))], Bg: colors[rng.Intn(len(colors))]}
		case 2:
			style = uv.Style{
				Fg: colors[rng.Intn(len(colors))], UnderlineColor: colors[rng.Intn(len(colors))],
				Attrs: uint8(rng.Intn(256)), Underline: uv.Underline(rng.Intn(6)),
			}
		}
		if rng.Intn(3) == 0 {
			link = links[rng.Intn(len(links))]
		}
		for range 1 + rng.Intn(9) {
			if len(line) == width {
				break
			}
			text := texts[rng.Intn(len(texts))]
			cell := uv.Cell{Content: text, Style: style, Link: link, Width: rng.Intn(3)}
			if rng.Intn(3) > 0 {
				cell.Width = min(ansi.StringWidth(text), 2)
			}
			line = append(line, cell)
		}
	}
	return line
}

// TestStyledRowsMatchLineRender requires the direct styled path to write what
// decoding each history line into cells and rendering it writes, for lines a
// terminal makes and for cells no program can easily make.
func TestStyledRowsMatchLineRender(t *testing.T) {
	for seed := range 300 {
		rng := rand.New(rand.NewSource(int64(seed)))
		width := 1 + rng.Intn(90)
		sb := NewScrollback(200)
		sb.PushLine(styledLine(40))
		for range 260 {
			switch rng.Intn(6) {
			case 0:
				sb.PushBlankLine(width)
			default:
				sb.PushLine(randomStyledRow(rng, width))
			}
		}
		checkStyledRows(t, sb, 0, sb.Len())
		checkStyledRows(t, sb, rng.Intn(sb.Len()), rng.Intn(sb.Len()+20))
		checkStyledRows(t, sb, -3, 7)
	}
	kept := 0
	for seed := range uint64(300) {
		e := NewEmulator(1+int(seed%90), 4)
		e.SetScrollbackMaxLines(400)
		script := vtgen.New(seed).Script(200)
		_, _ = e.WriteString(script.Bytes())
		_, _ = e.WriteString(strings.Repeat("\x1b[32mok\x1b[0m \x1b[1;4mline  \r\n", 20))
		kept += e.ScrollbackLen()
		if sb := e.scrs[0].scrollback; sb != nil {
			checkStyledRows(t, sb, 0, sb.Len())
		}
	}
	if kept == 0 {
		t.Fatal("no generated script reached the history")
	}
}

func TestStyledRowsStopWhenAsked(t *testing.T) {
	sb := NewScrollback(10)
	for range 5 {
		sb.PushLine(styledLine(20))
	}
	n := 0
	sb.eachStyled(0, 5, func(int, []byte) bool {
		n++
		return n < 2
	})
	if n != 2 {
		t.Fatalf("read %d rows after the stop, want 2", n)
	}
}

func BenchmarkScrollbackStyled(b *testing.B) {
	e := NewEmulator(150, 40)
	e.SetScrollbackMaxLines(10000)
	for i := range 11000 {
		fmt.Fprintf(e, "\x1b[3%dm%d\x1b[0m src/internal/session/file_%d.go:42: compiled package ok 0.%d s\r\n", i%8, i, i, i)
	}
	b.Run("render", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var out bytes.Buffer
			e.ScrollbackRows(0, e.ScrollbackLen(), func(_ int, line uv.Line) bool {
				out.WriteString(line.Render())
				return true
			})
		}
	})
	b.Run("direct", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var out bytes.Buffer
			e.ScrollbackStyledRows(0, e.ScrollbackLen(), func(_ int, row []byte) bool {
				out.Write(row)
				return true
			})
		}
	})
}
