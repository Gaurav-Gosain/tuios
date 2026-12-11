package roles

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// V2 is the palette of the chrome around a pane of colour card, from design
// v3's tokens (appui.DuskFor): the dark or the light set as the card is dark
// or light, turned to the card's hue inside the chroma band. The accent and
// the state colours are the tokens', whatever the theme.
func V2(card Color, termFg Color) *Palette {
	return fromTokens(appui.DuskFor(color.NRGBA{card.R, card.G, card.B, 0xff}), card, termFg)
}

func fromTokens(t appui.Tokens, card, termFg Color) *Palette {
	p := lightPalette
	if t.Dark {
		p = darkPalette
	}
	c := stdColor
	p.Sidebar = c(t.Ground)
	p.Card = card
	p.CardDim = card.Alpha(float32(p.CardDim.A) / 255)
	p.Text = c(t.Text)
	p.tiers = [2]Color{c(t.Text2), c(t.Text3)}
	p.Text4 = c(t.Text4)
	p.Pane = c(t.Pane)
	p.Raised = c(t.Raised)
	p.Well = c(t.Well)
	p.RowHover = c(t.Sel).Alpha(0.6)
	p.RowSelected = c(t.Sel)
	p.RowSelBorder = c(t.Line)
	p.CardBorder = c(t.Line)
	p.Edge, p.EdgeHigh = c(t.Line), c(t.Line2)
	p.Divider = c(t.Line)
	p.Chip, p.Kbd, p.KbdBorder = c(t.Fill), c(t.Fill), c(t.Line)
	p.Popover = c(t.Raised)
	p.Overlay = c(t.Scrim)
	p.ButtonBg = c(t.Fill2)
	p.Control = c(t.Fill2)
	p.ControlHover = c(t.Fill2).Mix(c(t.Text).Alpha(0.16), 0.5)
	p.PrimBg, p.PrimFg = c(t.PrimBg), c(t.PrimFg)
	for i := 0; i < 20 && Contrast(p.PrimFg, p.PrimBg) < 5.02; i++ {
		if Luminance(p.PrimFg) > Luminance(p.PrimBg) {
			p.PrimBg = Darker(p.PrimBg, 0.005)
		} else {
			p.PrimBg = Darker(p.PrimBg, -0.005)
		}
	}
	p.Accent = c(t.Accent)
	p.AccentSoft = p.Accent.Alpha(0.14)
	if !t.Dark {
		p.AccentSoft = p.Accent.Alpha(0.10)
	}
	p.Attention, p.AttnChip = c(t.Need), c(t.Need)
	p.AttnSoft = p.Attention.Alpha(0.12)
	p.Work = c(t.Work)
	p.Danger = c(t.Err)
	p.Done, p.OnDone = c(t.Ok), c(t.Ground)
	p.finish(termFg, card)
	return &p
}

// V2Ground is the window's ground (design v3's base surface) around a pane
// of colour card.
func V2Ground(card Color) Color {
	return stdColor(appui.DuskFor(color.NRGBA{card.R, card.G, card.B, 0xff}).Ground)
}
