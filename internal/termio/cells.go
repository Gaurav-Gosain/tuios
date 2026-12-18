package termio

import (
	"image/color"
	"runtime"
	"strings"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
)

type styleKey struct {
	style uv.Style
	link  uv.Link
}

type cellFrame struct {
	tab    *cell.Table
	buf    *cell.Buffer
	enc    *cell.Encoder
	styles map[styleKey]uint16
	out    []byte
	redo   bool
}

const maxFrameStyles = 60000

func (f *cellFrame) stale() bool {
	if f.tab.Styles() > maxFrameStyles {
		f.tab.Reset()
		clear(f.styles)
		f.redo = true
	}
	redo := f.redo
	f.redo = false
	return redo
}

func newCellFrame(caps cell.Caps) *cellFrame {
	enc := cell.NewEncoder(caps)
	enc.CallerCursor = true
	return &cellFrame{tab: cell.NewTable(), enc: enc, styles: make(map[styleKey]uint16, 64)}
}

func (f *cellFrame) size(w, h int) {
	if f.buf == nil {
		f.buf = cell.NewBuffer(w, h, f.tab)
		return
	}
	if f.buf.W != w || f.buf.H != h {
		f.buf.Resize(w, h)
	}
}

func (f *cellFrame) row(y int, line uv.Line, p colorprofile.Profile) {
	dst := f.buf.Row(y)
	n := min(len(line), len(dst))
	for x := range n {
		dst[x] = f.cell(&line[x], p)
	}
	for x := n; x < len(dst); x++ {
		dst[x] = cell.Blank
	}
	f.buf.Touch(y)
}

func (f *cellFrame) cell(c *uv.Cell, p colorprofile.Profile) cell.Cell {
	if c.Width == 0 && c.Content == "" {
		return cell.Cell{Style: f.style(&c.Style, &c.Link, p)}
	}
	st := f.style(&c.Style, &c.Link, p)
	content := c.Content
	if content == "" {
		content = " "
	}
	w := max(c.Width, 1)
	if len(content) == 1 && content[0] >= 0x20 && content[0] < 0x7f {
		return cell.Cell{Rune: uint32(content[0]), Style: st, Width: uint8(w)}
	}
	return f.tab.TextCell(content, w, st)
}

func (f *cellFrame) style(s *uv.Style, l *uv.Link, p colorprofile.Profile) uint16 {
	if *s == (uv.Style{}) && l.URL == "" {
		return 0
	}
	key := styleKey{*s, *l}
	if id, ok := f.styles[key]; ok {
		return id
	}
	conv := uv.ConvertStyle(*s, p)
	link := uv.ConvertLink(*l, p)
	cs := cell.Style{
		Fg:        cellColor(conv.Fg),
		Bg:        cellColor(conv.Bg),
		Ul:        cellColor(conv.UnderlineColor),
		Attrs:     cell.Attr(conv.Attrs),
		Underline: cell.Underline(conv.Underline),
	}
	if link.URL != "" {
		cs.Link = f.tab.Link(link.URL, linkID(link.Params))
	}
	id := f.tab.Style(cs)
	f.styles[key] = id
	return id
}

func (f *cellFrame) forget() {
	clear(f.styles)
	f.tab.Reset()
	f.enc.Invalidate()
	f.redo = true
}

func linkID(params string) string {
	for kv := range strings.SplitSeq(params, ":") {
		if v, ok := strings.CutPrefix(kv, "id="); ok {
			return v
		}
	}
	return ""
}

func cellColor(c color.Color) cell.Color {
	switch v := c.(type) {
	case nil:
		return cell.Default
	case ansi.BasicColor:
		return cell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return cell.Index(uint8(v))
	case ansi.RGBColor:
		return cell.RGB(v.R, v.G, v.B)
	case color.RGBA:
		return cell.RGB(v.R, v.G, v.B)
	}
	r, g, b, _ := c.RGBA()
	return cell.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

func encoderCaps(environ []string, o Output, p colorprofile.Profile) cell.Caps {
	caps := cell.CapUnderlineStyles
	if p != colorprofile.NoTTY {
		caps |= cell.CapHyperlinks
	}
	if o.Raw && runtime.GOOS == "linux" {
		caps |= cell.CapBackspace
	}
	all := cell.CapECH | cell.CapREP | cell.CapScroll
	term := uv.Environ(environ).Getenv("TERM")
	first, rest, _ := strings.Cut(term, "-")
	switch first {
	case "contour", "foot", "ghostty", "kitty", "rio", "st", "tmux", "wezterm", "alacritty":
		caps |= all
	case "xterm":
		if second, _, _ := strings.Cut(rest, "-"); second == "ghostty" || second == "kitty" || second == "rio" {
			caps |= all
		} else {
			caps |= all &^ cell.CapREP
		}
	case "screen":
		caps |= all &^ cell.CapREP
	case "linux":
		caps |= cell.CapECH
	}
	return caps
}
