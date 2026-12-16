package bench

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/vt"
)

// The frame benchmarks draw the same frames through Ultraviolet's buffer and
// renderer and through tuios.dev/cell, in immediate mode: each frame clears
// the buffer and draws the whole UI, as a Bubble Tea app does. They report
// time, allocations, bytes written per frame and the heap the setup holds.

type rgb struct{ r, g, b uint8 }

type look struct {
	fg, bg rgb
	bold   bool
	under  bool
	plain  bool // default colours
}

// One palette of looks, used by both libraries.
var looks = []look{
	{plain: true},
	{fg: rgb{230, 230, 230}, bg: rgb{40, 44, 52}, bold: true},   // 1 title bar
	{fg: rgb{171, 178, 191}, bg: rgb{33, 37, 43}},               // 2 sidebar
	{fg: rgb{255, 255, 255}, bg: rgb{62, 68, 81}, bold: true},   // 3 selected
	{fg: rgb{63, 185, 80}, bg: rgb{0, 0, 0}},                    // 4 green
	{fg: rgb{248, 81, 73}, bg: rgb{0, 0, 0}},                    // 5 red
	{fg: rgb{92, 99, 112}, bg: rgb{0, 0, 0}},                    // 6 border
	{fg: rgb{220, 223, 228}, bg: rgb{50, 54, 62}},               // 7 palette
	{fg: rgb{97, 175, 239}, bg: rgb{50, 54, 62}, under: true},   // 8 palette input
	{fg: rgb{255, 255, 255}, bg: rgb{97, 175, 239}, bold: true}, // 9 palette selected
	{fg: rgb{229, 192, 123}, bg: rgb{0, 0, 0}},                  // 10 spinner
}

type painter interface {
	clear()
	fill(x, y, w, h, look int)
	text(x, y int, s string, look int)
	parse(x, y int, s string) // a styled string, the View-string path
	flush(full bool) int      // encode and write, return bytes
}

// --- tuios.dev/cell

type cellPainter struct {
	b     *cell.Buffer
	enc   *cell.Encoder
	cache *cell.Cache
	out   []byte
	ids   []uint16
	n     int
}

func newCellPainter(w, h int, cached bool) *cellPainter {
	tab := cell.NewTable()
	p := &cellPainter{b: cell.NewBuffer(w, h, tab), enc: cell.NewEncoder(cell.DefaultCaps)}
	if cached {
		p.cache = cell.NewCache(tab, 2)
	}
	for _, l := range looks {
		st := cell.Style{}
		if !l.plain {
			st.Fg = cell.RGB(l.fg.r, l.fg.g, l.fg.b)
			st.Bg = cell.RGB(l.bg.r, l.bg.g, l.bg.b)
			if l.bold {
				st.Attrs |= cell.Bold
			}
			if l.under {
				st.Underline = cell.SingleUnderline
			}
		}
		p.ids = append(p.ids, tab.Style(st))
	}
	return p
}

func (p *cellPainter) clear() { p.b.Clear() }
func (p *cellPainter) fill(x, y, w, h, l int) {
	p.b.Fill(cell.Rect{X: x, Y: y, W: w, H: h}, cell.BlankStyle(p.ids[l]))
}
func (p *cellPainter) text(x, y int, s string, l int) { p.b.SetString(x, y, s, p.ids[l]) }
func (p *cellPainter) parse(x, y int, s string) {
	if p.cache != nil {
		p.cache.Draw(p.b, x, y, s)
		return
	}
	p.b.Parse(x, y, s, 0)
}
func (p *cellPainter) flush(full bool) int {
	if full {
		p.enc.Invalidate()
	}
	p.out = p.enc.Encode(p.out[:0], p.b, cell.Cursor{})
	if p.cache != nil {
		p.cache.EndFrame()
	}
	return len(p.out)
}

// --- Ultraviolet

type counter struct {
	n    int
	keep bool
	buf  []byte
}

func (c *counter) Write(p []byte) (int, error) {
	c.n += len(p)
	if c.keep {
		c.buf = append(c.buf, p...)
	}
	return len(p), nil
}

type uvPainter struct {
	scr    uv.ScreenBuffer
	r      *uv.TerminalRenderer
	w      *counter
	styles []uv.Style
	split  map[string][]gw
}

type gw struct {
	g string
	w int
}

func newUVPainter(w, h int) *uvPainter {
	c := &counter{}
	r := uv.NewTerminalRenderer(c, []string{"TERM=xterm-256color", "COLORTERM=truecolor"})
	r.SetColorProfile(colorprofile.TrueColor)
	r.Resize(w, h)
	r.SetFullscreen(true)
	r.SetScrollOptim(true)
	p := &uvPainter{scr: uv.NewScreenBuffer(w, h), r: r, w: c, split: map[string][]gw{}}
	p.scr.Method = ansi.GraphemeWidth
	for _, l := range looks {
		st := uv.Style{}
		if !l.plain {
			st.Fg = ansi.RGBColor{R: l.fg.r, G: l.fg.g, B: l.fg.b}
			st.Bg = ansi.RGBColor{R: l.bg.r, G: l.bg.g, B: l.bg.b}
			if l.bold {
				st.Attrs |= uv.AttrBold
			}
			if l.under {
				st.Underline = uv.UnderlineSingle
			}
		}
		p.styles = append(p.styles, st)
	}
	return p
}

func (p *uvPainter) clear() { p.scr.Clear() }
func (p *uvPainter) fill(x, y, w, h, l int) {
	p.scr.FillArea(&uv.Cell{Content: " ", Width: 1, Style: p.styles[l]}, uv.Rect(x, y, w, h))
}

// text writes cells directly. Grapheme splitting is done once per distinct
// string and kept, so Ultraviolet pays only for its cells and diff.
func (p *uvPainter) text(x, y int, s string, l int) {
	gs, ok := p.split[s]
	if !ok {
		for g, w := range cellstr.Graphemes(s) {
			gs = append(gs, gw{g, w})
		}
		p.split[s] = gs
	}
	st := p.styles[l]
	for _, g := range gs {
		c := uv.Cell{Content: g.g, Width: g.w, Style: st}
		p.scr.SetCell(x, y, &c)
		x += g.w
	}
}
func (p *uvPainter) parse(x, y int, s string) {
	uv.NewStyledString(s).Draw(p.scr, uv.Rect(x, y, p.scr.Width()-x, strings.Count(s, "\n")+1))
}
func (p *uvPainter) flush(full bool) int {
	before := p.w.n
	if full {
		p.r.Erase()
	}
	p.r.Render(p.scr.RenderBuffer)
	_ = p.r.Flush()
	return p.w.n - before
}

// --- scenes

const spinner = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"

var logLines = func() []string {
	l := make([]string, 10000)
	for i := range l {
		st := "passed"
		if i%3 == 0 {
			st = "failed"
		}
		l[i] = fmt.Sprintf("row %d | %s | %dms", i, st, i%997)
	}
	return l
}()

// dashboard draws a two-pane app: title bar, sidebar, a log pane with
// coloured status words, a border and a status line.
func dashboard(p painter, w, h, off int) {
	p.clear()
	p.fill(0, 0, w, 1, 1)
	p.text(1, 0, "tuios  workspace 1  agents 3  ─  日本語 ok", 1)
	p.fill(0, 1, 30, h-2, 2)
	for i := 0; i < h-3; i++ {
		l := 2
		if i == 4 {
			l = 3
			p.fill(0, 1+i, 30, 1, 3)
		}
		p.text(1, 1+i, fmt.Sprintf(" ● agent-%02d  running", i), l)
	}
	for y := 1; y < h-1; y++ {
		p.text(30, y, "│", 6)
	}
	for y := 1; y < h-1; y++ {
		ln := logLines[(off+y)%len(logLines)]
		p.text(32, y, ln, 0)
		if i := strings.Index(ln, "passed"); i >= 0 {
			p.text(32+i, y, "passed", 4)
		} else if i := strings.Index(ln, "failed"); i >= 0 {
			p.text(32+i, y, "failed", 5)
		}
	}
	p.text(0, h-1, "   main  ~/dev/tuios  ready", 0)
}

func palette(p painter, w, h, sel int) {
	pw, ph := 60, 15
	x, y := (w-pw)/2, (h-ph)/2
	p.fill(x, y, pw, ph, 7)
	p.text(x, y, "╭"+strings.Repeat("─", pw-2)+"╮", 7)
	for j := 1; j < ph-1; j++ {
		p.text(x, y+j, "│", 7)
		p.text(x+pw-1, y+j, "│", 7)
	}
	p.text(x, y+ph-1, "╰"+strings.Repeat("─", pw-2)+"╯", 7)
	p.text(x+2, y+1, "> split pane", 8)
	for i := range 10 {
		l := 7
		if i == sel {
			l = 9
			p.fill(x+1, y+3+i, pw-2, 1, 9)
		}
		p.text(x+3, y+3+i, fmt.Sprintf("Command number %d   ctrl+b %c", i, 'a'+i), l)
	}
}

type scene struct {
	name string
	w, h int
	full bool // force a full repaint every frame
	draw func(p painter, f int)
}

var scenes = []scene{
	{"full-redraw", 207, 55, true, func(p painter, f int) { dashboard(p, 207, 55, f) }},
	{"spinner", 207, 55, false, func(p painter, f int) {
		dashboard(p, 207, 55, 0)
		p.text(1, 54, string([]rune(spinner)[f%10]), 10)
	}},
	{"scroll-log", 120, 40, false, func(p painter, f int) {
		p.clear()
		off := f % (len(logLines) - 40)
		for y := range 39 {
			ln := logLines[off+y]
			p.text(0, y, ln, 0)
			if i := strings.Index(ln, "passed"); i >= 0 {
				p.text(i, y, "passed", 4)
			} else if i := strings.Index(ln, "failed"); i >= 0 {
				p.text(i, y, "failed", 5)
			}
		}
		p.text(0, 39, fmt.Sprintf("frame %d offset %d", f, off), 0)
	}},
	{"palette", 207, 55, false, func(p painter, f int) {
		dashboard(p, 207, 55, 0)
		switch f % 4 {
		case 1:
			palette(p, 207, 55, 0)
		case 2:
			palette(p, 207, 55, 1)
		case 3:
			palette(p, 207, 55, 2)
		}
	}},
}

// styledLog is the scroll-log scene as View strings, one per row.
func styledLog(off, y int) string {
	ln := logLines[off+y]
	if i := strings.Index(ln, "failed"); i >= 0 {
		return ln[:i] + "\x1b[38;2;248;81;73;48;2;0;0;0mfailed\x1b[m" + ln[i+6:]
	}
	i := strings.Index(ln, "passed")
	return ln[:i] + "\x1b[38;2;63;185;80;48;2;0;0;0mpassed\x1b[m" + ln[i+6:]
}

var stringScene = scene{"scroll-log-strings", 120, 40, false, func(p painter, f int) {
	p.clear()
	off := f % (len(logLines) - 40)
	for y := range 39 {
		p.parse(0, y, styledLog(off, y))
	}
	p.text(0, 39, fmt.Sprintf("frame %d offset %d", f, off), 0)
}}

func heapNow() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func runScene(b *testing.B, sc scene, mk func() painter) {
	h0 := heapNow()
	p := mk()
	sc.draw(p, 0)
	p.flush(true)
	held := heapNow() - h0
	f, bytes, frames := 1, 0, 0
	for b.Loop() {
		sc.draw(p, f)
		bytes += p.flush(sc.full)
		f++
		frames++
	}
	b.ReportMetric(float64(bytes)/float64(frames), "out-B/frame")
	b.ReportMetric(float64(held), "held-B")
	runtime.KeepAlive(p)
}

func BenchmarkFrame(b *testing.B) {
	for _, sc := range scenes {
		b.Run(sc.name+"/ultraviolet", func(b *testing.B) {
			runScene(b, sc, func() painter { return newUVPainter(sc.w, sc.h) })
		})
		b.Run(sc.name+"/cell", func(b *testing.B) {
			runScene(b, sc, func() painter { return newCellPainter(sc.w, sc.h, false) })
		})
	}
	sc := stringScene
	b.Run(sc.name+"/ultraviolet", func(b *testing.B) {
		runScene(b, sc, func() painter { return newUVPainter(sc.w, sc.h) })
	})
	b.Run(sc.name+"/cell-parse", func(b *testing.B) {
		runScene(b, sc, func() painter { return newCellPainter(sc.w, sc.h, false) })
	})
	b.Run(sc.name+"/cell-cache", func(b *testing.B) {
		runScene(b, sc, func() painter { return newCellPainter(sc.w, sc.h, true) })
	})
}

// TestFramesAgree draws each scene through both libraries, replays both
// outputs into tuios's emulator, and checks that the two screens match and
// that the cell output draws its buffer.
func TestFramesAgree(t *testing.T) {
	for _, sc := range append(scenes, stringScene) {
		cp := newCellPainter(sc.w, sc.h, true)
		up := newUVPainter(sc.w, sc.h)
		up.w.keep = true
		ce, ue := vt.NewEmulator(sc.w, sc.h), vt.NewEmulator(sc.w, sc.h)
		for f := range 12 {
			sc.draw(cp, f)
			cp.flush(sc.full)
			ce.Write(cp.out)
			sc.draw(up, f)
			up.w.buf = up.w.buf[:0]
			up.flush(sc.full)
			ue.Write(up.w.buf)
			if d := screenDiff(ce, cp.b, cell.DefaultCaps); d != "" {
				t.Fatalf("%s frame %d: cell output does not draw the buffer: %s", sc.name, f, d)
			}
			for y := range sc.h {
				for x := range sc.w {
					a, b := ce.CellAt(x, y), ue.CellAt(x, y)
					ac, bc := a.Content, b.Content
					if ac == "" {
						ac = " "
					}
					if bc == "" {
						bc = " "
					}
					as, bs := a.Style, b.Style
					if ac == " " && bc == " " {
						// A blank shows only its background.
						as, bs = uv.Style{Bg: as.Bg}, uv.Style{Bg: bs.Bg}
					}
					if ac != bc || a.Width != b.Width || !as.Equal(&bs) {
						t.Fatalf("%s frame %d at %d,%d: cell draws %q %+v, ultraviolet %q %+v", sc.name, f, x, y, ac, a.Style, bc, b.Style)
					}
				}
			}
		}
	}
}
