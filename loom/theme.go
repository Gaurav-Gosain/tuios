package loom

import (
	"image/color"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

// ThemePalette returns the palette of a fitted tuios.dev/ui theme, so a
// surface draws in the same colours as the kit parts around it. The TML
// roles map to the theme's tokens: panel is the canvas, canvas the sunken
// well, surface and card the raised grounds, fg, dim and mute the three ink
// tiers, the status roles their families, and the series the theme's chart
// series. ascii picks loom's ASCII glyphs and drops every colour.
func ThemePalette(t *token.Fitted, ascii bool) *Palette {
	d := TrueColor
	switch t.Depth() {
	case token.Color256:
		d = Color256
	case token.Color16:
		d = Color16
	case token.NoColor:
		d = ASCII
	}
	if ascii {
		d = ASCII
	}
	p := NewPalette(d, themeRoles(t))
	p.theme = t
	p.themeOnce.Do(func() {})
	return p
}

// Theme returns the fitted kit theme the palette draws with. A palette made
// with NewPalette or DefaultPalette derives one from its own colours.
func (p *Palette) Theme() *token.Fitted {
	if p == nil {
		return nil
	}
	p.themeOnce.Do(p.deriveTheme)
	return p.theme
}

func themeRoles(t *token.Fitted) map[string]color.Color {
	ink := t.Ink(token.Canvas, 0)
	fam := func(f token.Family) token.Fam { return t.Family(f, token.Canvas, 0) }
	acc := fam(token.Accent)
	roles := map[string]color.Color{
		"panel":   tokenColor(t.Fill(token.Canvas, 0).Bg),
		"canvas":  tokenColor(t.Fill(token.Sunken, 0).Bg),
		"surface": tokenColor(t.Fill(token.Surface, 0).Bg),
		"card":    tokenColor(t.Fill(token.Raised, 0).Bg),
		"fg":      tokenColor(ink.Fg.Color), "dim": tokenColor(ink.Muted.Color), "mute": tokenColor(ink.Faint.Color),
		"edge":          tokenColor(t.Lines(token.Canvas).Border),
		RoleTrack:       tokenColor(t.Lines(token.Canvas).Border),
		"accent":        tokenColor(acc.Solid),
		"accent-bright": tokenColor(acc.Text.Color),
		"accent-tint":   tokenColor(acc.Tint),
		RolePill:        tokenColor(acc.OnSolid),
		RoleCursor:      tokenColor(t.Fill(token.Canvas, token.Selected).Bg),
	}
	for _, f := range []struct {
		role string
		fam  token.Family
	}{{"success", token.Success}, {"warning", token.Warning}, {"error", token.Danger}, {"info", token.Info}} {
		x := fam(f.fam)
		roles[f.role] = tokenColor(x.Text.Color)
		roles[f.role+"-tint"] = tokenColor(x.Tint)
	}
	roles["attention"], roles["busy"] = roles["warning"], roles["info"]
	for i := range 6 {
		roles["series"+string(rune('1'+i))] = tokenColor(t.Series(i))
	}
	heat := [5]string{RoleHeat1, RoleHeat2, RoleHeat3, RoleHeat4, RoleHeat5}
	if t.Depth() >= token.Color16 {
		for i, n := range [5]uint8{8, 4, 12, 5, 13} {
			roles[heat[i]] = tokenColor(token.ANSI(n))
		}
	} else {
		ground, top := t.Shown(t.Fill(token.Canvas, 0).Bg), t.Shown(acc.Solid)
		for i := range heat {
			c := token.Mix(ground, top, 0.12+0.22*float64(i))
			if t.Depth() == token.Color256 {
				roles[heat[i]] = tokenColor(token.Indexed(token.To256(c)))
			} else {
				roles[heat[i]] = tokenColor(token.Truecolor(c))
			}
		}
	}
	for k, c := range roles {
		if c == nil {
			delete(roles, k)
		}
	}
	return roles
}

func tokenColor(c token.Color) color.Color { return fromCell(cell.Color(c)) }

func (p *Palette) deriveTheme() {
	pick := func(roles ...string) color.Color {
		for _, r := range roles {
			if c := p.Color(r); c != nil {
				return c
			}
		}
		return nil
	}
	accent := pick("accent", "accent-bright", "info")
	if accent == nil {
		accent = color.RGBA{R: 0x6B, G: 0x50, B: 0xFF, A: 0xFF}
	}
	th, err := token.Derive(token.Seeds{
		Ground: pick("panel", "canvas"), Ink: pick("fg"), Accent: accent,
		Success: pick("success"), Warning: pick("warning"), Danger: pick("error"), Info: pick("info"),
	})
	if err != nil {
		return
	}
	d := token.TrueColor
	switch p.Depth {
	case Color256:
		d = token.Color256
	case Color16:
		d = token.Color16
	case ASCII:
		d = token.NoColor
	}
	p.theme = th.Fit(d)
}
