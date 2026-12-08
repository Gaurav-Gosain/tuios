package roles

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// V2 is the palette of design v2 around a pane of colour card: the chrome
// tokens tuios-mobile uses too (appui.Tokens), the dark or the light set as
// the card is dark or light, with the card's hue at a chroma of at most
// appui.MaxChromeChroma. The accent and the state colours are the tokens',
// whatever the theme. Amber marks an agent that waits only as a dot or an
// icon tint: the text, chip and soft fill roles of attention are neutral.
func V2(card Color, termFg Color) *Palette {
	return fromTokens(appui.ForGround(color.NRGBA{card.R, card.G, card.B, 0xff}), card, termFg)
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
	p.RowHover = c(t.Well)
	p.RowSelected = c(t.Sel)
	p.RowSelBorder = c(t.Line)
	p.CardBorder = c(t.Line)
	p.Edge, p.EdgeHigh = c(t.Line), c(t.Line2)
	p.Divider = c(t.Line)
	p.Chip, p.Kbd, p.KbdBorder = c(t.Fill), c(t.Fill), c(t.Line)
	p.Popover = c(t.Raised)
	p.Overlay = c(t.Scrim)
	if t.Dark {
		p.ButtonBg = c(t.Raised).Mix(c(t.Text), 0.1)
	}
	p.Control = c(t.Fill2)
	p.ControlHover = c(t.Fill2).Mix(c(t.Text).Alpha(0.16), 0.5)
	p.PrimBg, p.PrimFg = c(t.PrimBg), c(t.PrimFg)
	p.Accent = c(t.Accent)
	p.Attention, p.AttnChip = c(t.Need), c(t.Need)
	p.AttnSoft = p.Attention.Alpha(0.12)
	if t.Dark {
		p.AttnSoft = p.Attention.Alpha(0.15)
	}
	p.Work = c(t.Work)
	p.Danger = c(t.Err)
	p.Done, p.OnDone = c(t.Ok), c(t.Ground)
	p.finish(termFg, card)
	p.AttnText, p.AttnChip, p.AttnSoft = p.Text, p.Text, c(t.Fill)
	return &p
}

// V2Ground is the window's ground of design v2 around a pane of colour
// card.
func V2Ground(card Color) Color {
	return stdColor(appui.ForGround(color.NRGBA{card.R, card.G, card.B, 0xff}).Ground)
}
