package theme

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"tuios.dev/ui/token"
)

const lookStep = 0.15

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
