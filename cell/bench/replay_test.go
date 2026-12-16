package bench

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
	"tuios.dev/vt"
)

// The replay tests feed the encoder's output into tuios's own terminal
// emulator and check that the emulator's screen matches the buffer, cell by
// cell, after every frame.

func normColor(c color.Color) cell.Color {
	switch v := c.(type) {
	case nil:
		return cell.Default
	case ansi.BasicColor:
		return cell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return cell.Index(uint8(v))
	case ansi.RGBColor:
		return cell.RGB(v.R, v.G, v.B)
	}
	r, g, b, _ := c.RGBA()
	return cell.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

func cellText(b *cell.Buffer, c cell.Cell) string {
	single := cell.NewBuffer(1, 1, b.Tab)
	single.Cells[0] = c
	if c.Width == 2 {
		single = cell.NewBuffer(2, 1, b.Tab)
		single.Cells[0] = c
		single.Cells[1] = cell.Cell{Style: c.Style}
	}
	return single.String()
}

// screenDiff returns the first difference between the emulator screen and
// the buffer, or "".
func screenDiff(emu *vt.Emulator, b *cell.Buffer, caps cell.Caps) string {
	for y := range b.H {
		for x := range b.W {
			c := b.Cells[y*b.W+x]
			ec := emu.CellAt(x, y)
			if ec == nil {
				return fmt.Sprintf("%d,%d: no emulator cell", x, y)
			}
			if c.Width == 0 {
				if ec.Width != 0 {
					return fmt.Sprintf("%d,%d: want continuation, got %q w%d", x, y, ec.Content, ec.Width)
				}
				continue
			}
			want := cellText(b, c)
			got := ec.Content
			if got == "" {
				got = " "
			}
			if want == "" {
				want = " "
			}
			if got != want || ec.Width != int(c.Width) {
				return fmt.Sprintf("%d,%d: want %q w%d, got %q w%d", x, y, want, c.Width, got, ec.Width)
			}
			st := b.Tab.StyleOf(c.Style)
			ws := normStyle(st, caps)
			gs := cell.Style{
				Fg: normColor(ec.Style.Fg), Bg: normColor(ec.Style.Bg), Ul: normColor(ec.Style.UnderlineColor),
				Attrs: cell.Attr(ec.Style.Attrs), Underline: cell.Underline(ec.Style.Underline),
			}
			if c.IsBlank() && ws.Attrs&(cell.Reverse|cell.Conceal|cell.Strikethrough) == 0 && ws.Underline == 0 {
				// A blank shows only its background.
				ws, gs = cell.Style{Bg: ws.Bg}, cell.Style{Bg: gs.Bg}
			}
			if ws != gs {
				return fmt.Sprintf("%d,%d %q: want style %+v, got %+v", x, y, want, ws, gs)
			}
			wl := ""
			if st.Link != 0 && caps&cell.CapHyperlinks != 0 {
				wl = b.Tab.LinkOf(st.Link).URI
			}
			if ec.Link.URL != wl {
				return fmt.Sprintf("%d,%d: want link %q, got %q", x, y, wl, ec.Link.URL)
			}
		}
	}
	return ""
}

// normStyle is the part of a style the emulator keeps and the caps allow.
func normStyle(st cell.Style, caps cell.Caps) cell.Style {
	st.Link = 0
	st.Attrs &^= cell.Overline
	for n := range uint8(16) {
		if st.Ul == cell.ANSI(n) {
			st.Ul = cell.Index(n) // 58 has no 16-colour form
		}
	}
	if caps&cell.CapUnderlineStyles == 0 {
		st.Ul = 0
		if st.Underline != 0 {
			st.Underline = cell.SingleUnderline
		}
	}
	return st
}

var textPieces = []string{
	"hello", "the quick", " ", "    ", "x", "日本語", "テ", "👍🏽", "👨‍👩‍👧", "🇯🇵", "é", "❤️",
	"────────", "│", "abcdefghijklmnop", "........", "===", "a", "  ab  ",
}

type gen struct {
	rng    *rand.Rand
	tab    *cell.Table
	styles []uint16
}

func newGen(seed uint64, tab *cell.Table) *gen {
	g := &gen{rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), tab: tab}
	g.styles = append(g.styles, 0)
	colors := []cell.Color{cell.Default, cell.ANSI(1), cell.ANSI(12), cell.Index(200), cell.RGB(10, 200, 30), cell.RGB(250, 250, 250)}
	for range 14 {
		st := cell.Style{
			Fg:    colors[g.rng.IntN(len(colors))],
			Bg:    colors[g.rng.IntN(len(colors))],
			Attrs: cell.Attr(g.rng.IntN(1 << 9)),
		}
		if g.rng.IntN(3) == 0 {
			st.Underline = cell.Underline(g.rng.IntN(6))
			st.Ul = colors[g.rng.IntN(len(colors))]
		}
		if g.rng.IntN(4) == 0 {
			st.Link = tab.Link(fmt.Sprintf("https://e.x/%d", g.rng.IntN(3)), "")
		}
		g.styles = append(g.styles, tab.Style(st))
	}
	return g
}

func (g *gen) style() uint16 { return g.styles[g.rng.IntN(len(g.styles))] }

func (g *gen) text() string {
	var b strings.Builder
	for k := g.rng.IntN(4) + 1; k > 0; k-- {
		b.WriteString(textPieces[g.rng.IntN(len(textPieces))])
	}
	return b.String()
}

// step changes the buffer the way an app does between frames.
func (g *gen) step(b *cell.Buffer) {
	switch g.rng.IntN(10) {
	case 0, 1, 2:
		b.SetString(g.rng.IntN(b.W+4)-2, g.rng.IntN(b.H), g.text(), g.style())
	case 3:
		r := cell.Rect{X: g.rng.IntN(b.W), Y: g.rng.IntN(b.H), W: g.rng.IntN(b.W), H: g.rng.IntN(4) + 1}
		b.Fill(r, cell.BlankStyle(g.style()))
	case 4:
		// Scroll a region, as a log view does.
		top := g.rng.IntN(b.H / 2)
		bot := b.H - 1 - g.rng.IntN(b.H/3)
		n := g.rng.IntN(3) + 1
		for y := top; y+n <= bot; y++ {
			copy(b.Row(y), b.Row(y+n))
			b.Touch(y)
		}
		for y := max(bot-n+1, top); y <= bot; y++ {
			b.Fill(cell.Rect{X: 0, Y: y, W: b.W, H: 1}, cell.Blank)
			b.SetString(0, y, g.text(), g.style())
		}
	case 5:
		b.Parse(g.rng.IntN(b.W), g.rng.IntN(b.H), "\x1b[1;38;2;10;20;30mbold\x1b[22;4:3;58;5;9m curly\x1b[m \x1b]8;;https://p.x\x1b\\link\x1b]8;;\x1b\\ \x1b[7mrev\x1b[27;9mstr", 0)
	case 6:
		b.Clear()
	case 7:
		x := g.rng.IntN(b.W)
		y := g.rng.IntN(b.H)
		b.SetString(x, y, strings.Repeat(textPieces[g.rng.IntN(len(textPieces))], 3), g.style())
	default:
		// Nothing changes, but rows are marked dirty.
		b.Touch(g.rng.IntN(b.H))
	}
}

func replay(t *testing.T, seed uint64, frames int, caps cell.Caps) {
	t.Helper()
	const w, h = 40, 12
	tab := cell.NewTable()
	b := cell.NewBuffer(w, h, tab)
	g := newGen(seed, tab)
	enc := cell.NewEncoder(caps)
	emu := vt.NewEmulator(w, h)
	var out []byte
	for f := range frames {
		for k := g.rng.IntN(4) + 1; k > 0; k-- {
			g.step(b)
		}
		cur := cell.Cursor{X: g.rng.IntN(w), Y: g.rng.IntN(h), Visible: g.rng.IntN(2) == 0}
		out = enc.Encode(out[:0], b, cur)
		if _, err := emu.Write(out); err != nil {
			t.Fatal(err)
		}
		if d := screenDiff(emu, b, caps); d != "" {
			t.Fatalf("seed %d caps %b frame %d: %s\noutput %q", seed, caps, f, d, out)
		}
		if cur.Visible {
			if p := emu.CursorPosition(); p.X != cur.X || p.Y != cur.Y {
				t.Fatalf("seed %d frame %d: cursor at %v, want %d,%d", seed, f, p, cur.X, cur.Y)
			}
		}
	}
}

func TestEncodeReplay(t *testing.T) {
	capSets := []cell.Caps{cell.DefaultCaps, 0, cell.CapScroll, cell.CapECH | cell.CapREP, cell.DefaultCaps &^ cell.CapBCE}
	for seed := range uint64(200) {
		replay(t, seed, 60, capSets[seed%uint64(len(capSets))])
	}
}

func FuzzEncodeReplay(f *testing.F) {
	f.Add(uint64(1), uint16(cell.DefaultCaps))
	f.Add(uint64(7), uint16(0))
	f.Fuzz(func(t *testing.T, seed uint64, caps uint16) {
		replay(t, seed, 40, cell.Caps(caps)&(cell.DefaultCaps))
	})
}

var _ = uv.Cell{}
