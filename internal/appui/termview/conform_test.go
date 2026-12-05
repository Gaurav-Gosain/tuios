package termview

import (
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestFrameMatchesTheEmulator feeds each capture of vt's conformance corpus
// to a Term as the daemon's frames would carry it, and holds every cell of
// the Frame to the same cell of a bare emulator fed the same bytes: the
// text, the column, and the colours after the palette. A view paints the
// Frame, so a cell the Frame gets wrong is a cell every app shows wrong.
// The way it could pass wrongly: the reference reads the same emulator code
// as the Term. That is the point: the Frame layer is what is under test.
func TestFrameMatchesTheEmulator(t *testing.T) {
	files, err := filepath.Glob("../../../vt/testdata/corpus/*.bin")
	if err != nil || len(files) == 0 {
		t.Fatalf("no corpus: %v", err)
	}
	pal := testPalette()
	cases := map[string][]byte{
		"backgrounds": []byte("\x1b[41mred\x1b[0m \x1b[48;5;4mblue\x1b[0m \x1b[48;5;200mpink\x1b[0m \x1b[48;2;1;2;3mrgb\x1b[0m\r\n"),
		"reverse":     []byte("\x1b[7mreverse\x1b[0m \x1b[7;31mred reverse\x1b[0m \x1b[7;42mon green\x1b[0m\r\n"),
		"attributes":  []byte("\x1b[1mbold\x1b[22m \x1b[3mitalic\x1b[23m \x1b[4munder\x1b[24m \x1b[9mstrike\x1b[0m\r\n"),
		"wide":        []byte("a\u4e2d\u6587b \U0001F600x e\u0301 \x1b[44m\u4e2d\x1b[0m|\r\n"),
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cases[filepath.Base(path)] = data
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			const cols, rows = 80, 24
			ref := vt.NewEmulator(cols, rows)
			_, _ = ref.Write(data)

			term := New(cols, rows, pal, nil)
			for i := 0; i < len(data); i += 97 {
				term.Apply(daemonclient.PaneFrameOutput, outputFrame(data[i:min(i+97, len(data))]))
			}
			checkFrame(t, "output frames", term.Frame(), ref, pal)

			snap := New(10, 5, pal, nil)
			snap.Apply(daemonclient.PaneFrameSnapshot, snapshotFrame(cols, rows, data))
			checkFrame(t, "a snapshot", snap.Frame(), ref, pal)
		})
	}
}

func checkFrame(t *testing.T, how string, f Frame, ref *vt.Emulator, pal Palette) {
	t.Helper()
	if f.Cols != ref.Width() || f.Rows != ref.Height() {
		t.Fatalf("%s: the frame is %dx%d, the emulator %dx%d", how, f.Cols, f.Rows, ref.Width(), ref.Height())
	}
	for y, line := range f.Lines {
		col := 0
		for _, run := range line.Runs {
			if run.Col != col {
				t.Fatalf("%s: row %d: a run starts at column %d, the last one ended at %d", how, y, run.Col, col)
			}
			col += run.Cells
			x := run.Col
			for _, g := range splitCells(run.Text) {
				c := ref.CellAt(x, y)
				want, width := " ", 1
				var fg, bg color.Color = pal.Fg, nil
				if c != nil {
					if c.Content != "" {
						want = c.Content
					}
					width = max(c.Width, 1)
					fg, bg = pal.resolve(c.Style.Fg, pal.Fg), pal.resolve(c.Style.Bg, nil)
					if c.Style.Attrs&uv.AttrReverse != 0 {
						if bg == nil {
							bg = pal.Bg
						}
						fg, bg = bg, fg
					}
				}
				if g != want {
					t.Fatalf("%s: cell %d,%d is %q in the frame and %q in the emulator", how, x, y, g, want)
				}
				if !sameColor(run.Fg, fg) || !sameColor(run.Bg, bg) {
					t.Fatalf("%s: cell %d,%d %q has colours %v on %v in the frame and %v on %v in the emulator", how, x, y, g, run.Fg, run.Bg, fg, bg)
				}
				x += width
			}
		}
		if col != f.Cols {
			t.Fatalf("%s: row %d covers %d columns of %d", how, y, col, f.Cols)
		}
	}
}

func splitCells(s string) []string {
	var out []string
	for len(s) > 0 {
		g, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if g == "" {
			break
		}
		out = append(out, g)
		s = s[len(g):]
	}
	return out
}

func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func outputFrame(b []byte) []byte {
	return append(make([]byte, 8), b...)
}

func snapshotFrame(cols, rows int, b []byte) []byte {
	head := make([]byte, 12)
	binary.BigEndian.PutUint16(head[8:], uint16(cols))
	binary.BigEndian.PutUint16(head[10:], uint16(rows))
	return append(head, b...)
}

func testPalette() Palette {
	p := Palette{Fg: color.RGBA{0xc0, 0xc0, 0xc0, 0xff}, Bg: color.RGBA{0x10, 0x10, 0x10, 0xff}, Cursor: color.White}
	for i := range p.ANSI {
		p.ANSI[i] = color.RGBA{uint8(i * 16), uint8(255 - i*16), uint8(i * 7), 0xff}
	}
	return p
}

// TestSelectionCopiesTheScreen selects whole rows of a corpus capture and
// holds the copied text to the emulator's own rows, wide characters and
// trailing blanks included.
func TestSelectionCopiesTheScreen(t *testing.T) {
	data, err := os.ReadFile("../../../vt/testdata/corpus/unicode.bin")
	if err != nil {
		t.Fatal(err)
	}
	ref := vt.NewEmulator(80, 24)
	_, _ = ref.Write(data)
	term := New(80, 24, testPalette(), nil)
	term.Apply(daemonclient.PaneFrameOutput, outputFrame(data))
	term.Select(term.PointAt(0, 0))
	term.Extend(term.PointAt(79, 23))
	var want []string
	for y := range 24 {
		var b strings.Builder
		for x := range 80 {
			c := ref.CellAt(x, y)
			switch {
			case c == nil:
				b.WriteByte(' ')
			case c.Width == 0 && c.Content == "":
			case c.Content == "":
				b.WriteByte(' ')
			default:
				b.WriteString(c.Content)
			}
		}
		want = append(want, strings.TrimRight(b.String(), " "))
	}
	if got := term.SelectedText(); got != strings.Join(want, "\n") {
		t.Fatalf("the selection copied\n%q\nthe emulator holds\n%q", got, strings.Join(want, "\n"))
	}
}
