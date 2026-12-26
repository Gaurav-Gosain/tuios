package kitlook

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"tuios.dev/cell"
	"tuios.dev/ui"
	_ "tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

// Look is how a kit slot draws on one ground: its colours, and whether its
// text is bold or reversed. At 16 colours a slot with no fill is reversed.
type Look struct {
	Fg, Bg  color.Color
	Bold    bool
	Reverse bool
}

type slotKey struct {
	slot ui.Slot
	g    token.Ground
	st   token.State
}

var looks struct {
	ptr   *chromekit.Palette
	pal   chromekit.Palette
	fit   *token.Fitted
	frame *ui.Frame
	m     map[slotKey]Look
}

// Slot is the look of the kit slot name in tone, drawn on the chrome ground
// on. It keeps each answer until the palette changes, so a caller can ask
// for it every frame.
func Slot(p *chromekit.Palette, name string, tone ui.Tone, on color.Color) Look {
	return SlotIn(p, name, tone, 0, on)
}

// SlotIn is Slot in state st, such as a selected or hovered list row.
func SlotIn(p *chromekit.Palette, name string, tone ui.Tone, st token.State, on color.Color) Look {
	fit := Theme(p)
	memo.Lock()
	defer memo.Unlock()
	if looks.fit != fit || (looks.ptr != p && looks.pal != *p) {
		looks.ptr, looks.pal, looks.fit = p, *p, fit
		looks.frame = ui.NewFrame(1, 1, fit)
		looks.m = make(map[slotKey]Look, 16)
	}
	k := slotKey{ui.SlotOf(name).Tone(tone), groundOf(p, on), st}
	if l, ok := looks.m[k]; ok {
		return l
	}
	f := looks.frame
	s := f.Buf.Tab.StyleOf(f.StyleOn(k.slot, k.g, st))
	l := Look{Fg: Color(s.Fg), Bg: Color(s.Bg), Bold: s.Attrs&cell.Bold != 0, Reverse: s.Attrs&cell.Reverse != 0}
	if l.Bg == nil && !l.Reverse {
		l.Bg = on
	}
	looks.m[k] = l
	return l
}

func groundOf(p *chromekit.Palette, on color.Color) token.Ground {
	switch {
	case same(on, p.Canvas):
		return token.Canvas
	case same(on, p.Surface):
		return token.Overlay
	}
	return token.Raised
}

func same(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	r1, g1, b1, a1 := a.RGBA()
	r2, g2, b2, a2 := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2 && a1 == a2
}
