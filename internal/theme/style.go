package theme

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"tuios.dev/ui/token"
)

const lookStep = 0.15

// Stacked is p for a panel that opens over another panel: one look step
// further from the ground, so the two panels stay apart. A framed look and
// the classic look keep p, since an edge or a float already separates them.
func Stacked(p chromekit.Palette) chromekit.Palette {
	l := chromekit.CurrentLook()
	if l == (token.Look{}) || l.Framed() || chromekit.CurrentDepth() == chromekit.Depth16 || p.Surface == nil {
		return p
	}
	light := ContrastRatio(p.Surface, color.Black) > ContrastRatio(p.Surface, color.White)
	up := func(c color.Color) color.Color {
		if c == nil {
			return nil
		}
		if light {
			return chromekit.Darker(c, 1+lookStep)
		}
		return chromekit.Lighter(c, 1+lookStep)
	}
	band := p.Panel != p.Surface
	under := p.Surface
	p.Surface, p.Panel, p.Card = up(p.Surface), up(p.Panel), up(p.Card)
	if band {
		p.Panel = chromekit.MixColors(p.Surface, under, 0.5)
	}
	p.RowSel, p.RowSelQuiet, p.Hover = up(p.RowSel), up(p.RowSelQuiet), up(p.Hover)
	return p
}

func lookRamp(p *chromekit.Palette, d chromekit.Depth, ground, pane color.Color, light bool) {
	l := chromekit.CurrentLook()
	if l == (token.Look{}) || d == chromekit.Depth16 {
		return
	}
	base := ground
	if pane != nil || base == nil {
		return
	}
	raw := func(r float64) color.Color {
		if light {
			return chromekit.Darker(base, r)
		}
		return chromekit.Lighter(base, r)
	}
	if p.Fg != nil && ContrastRatio(p.Fg, raw(1+2*lookStep+0.25)) < ContrastFloor {
		return
	}
	up := raw
	down := func(r float64) color.Color {
		if light {
			return chromekit.Lighter(base, r)
		}
		return chromekit.Darker(base, r)
	}
	lift := l.Surface
	if lift == 0 && !l.Framed() && l.Edge != token.EdgeSpine {
		lift = 1
	}
	ratio := 1 + lookStep*float64(lift)
	switch {
	case lift > 0:
		p.Surface = up(ratio)
	case lift < 0:
		ratio = 1 + lookStep*float64(-lift)
		p.Surface = down(ratio)
	default:
		p.Surface = base
	}
	p.Panel = p.Surface
	if lift >= 2 {
		p.Panel = up(1 + lookStep*float64(lift-1))
	}
	p.Canvas = base
	if lift >= 0 {
		p.Card = up(ratio + 0.25)
	} else {
		p.Card = up(1.12)
	}
	tint := func(t float64) color.Color { return chromekit.MixColors(p.Surface, p.Accent, t) }
	switch l.Select {
	case token.SelectFill:
		p.RowSel = up(ratio + 0.22)
	case token.SelectBar:
		p.RowSel = tint(0.16)
	case token.SelectText:
		p.RowSel = tint(0.10)
	case token.SelectPill:
		p.RowSel = tint(0.30)
	}
}
