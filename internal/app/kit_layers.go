package app

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
)

var kitPlainASCII = func() ui.Glyphs {
	g := ui.ASCIIGlyphs
	g.LipTop, g.LipBottom, g.Bar = ' ', ' ', '|'
	return g
}()

type kitSurface struct {
	frame *ui.Frame
	prev  []kcell.Cell
	gen   uint64
	blank string
}

type kitLayers struct {
	byID map[string]*kitSurface
	blit kitlook.Blitter
}

func (k *kitLayers) begin(id string, w, h int, pal chromekit.Palette, nerd bool) *ui.Frame {
	if k.byID == nil {
		k.byID = make(map[string]*kitSurface, 4)
	}
	s := k.byID[id]
	th := kitlook.Theme(pal)
	if s == nil {
		s = &kitSurface{frame: ui.NewFrame(w, h, th)}
		k.byID[id] = s
	}
	f := s.frame
	if f.Buf.W != w || f.Buf.H != h {
		f.Buf.Resize(w, h)
	}
	f.Theme = th
	f.Motion = motion.Off
	switch {
	case chromekit.UseASCII():
		f.Glyph = &kitPlainASCII
	case nerd:
		f.Glyph = &ui.NerdGlyphs
	default:
		f.Glyph = &ui.ASCIIGlyphs
	}
	f.Begin(time.Now())
	f.Buf.Fill(kcell.Rect{W: w, H: h}, kcell.Cell{Width: 1})
	return f
}

func (k *kitLayers) end(id string) string {
	s := k.byID[id]
	b := s.frame.Buf
	if !slices.Equal(s.prev, b.Cells) {
		s.prev = append(s.prev[:0], b.Cells...)
		s.gen++
	}
	if w, h := b.W, b.H; len(s.blank) != h*(w+1)-1 || h == 0 {
		line := strings.Repeat(" ", w)
		s.blank = strings.Repeat(line+"\n", max(h-1, 0)) + line
	}
	return s.blank
}

func (k *kitLayers) of(id, content string) *kitSurface {
	if s := k.byID[id]; s != nil && len(content) == len(s.blank) && content == s.blank {
		return s
	}
	return nil
}
