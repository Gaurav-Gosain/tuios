package token

import "image/color"

// Ramps are the explicit colours of a host that has crafted its own theme.
// FromRamps keeps every given colour exactly at truecolor, and fits it to
// 256 and 16 colours as it fits a derived theme. A nil field is derived as
// Derive derives it.
type Ramps struct {
	// Grounds are the levels of the ramp, indexed by Ground: Canvas, Sunken,
	// Surface, Raised and Overlay. Grounds[Canvas] is the ground seed.
	Grounds [nGround]color.Color
	// Ink, Muted and Faint are the three text tiers.
	Ink, Muted, Faint color.Color
	// Accent is required. Success, Warning, Danger and Info are the status
	// colours.
	Accent, Success, Warning, Danger, Info color.Color
	// Selected is the fill of a selected row, Focused the fill of a selected
	// row that has the keyboard, and Hover the fill under the pointer. Each
	// one is the same on every ground.
	Selected, Focused, Hover color.Color
	// ANSI is the terminal's sixteen-colour palette, when known.
	ANSI []color.Color
}

type exact struct {
	on                  bool
	muted, faint        RGB
	hasMuted, hasFaint  bool
	sel, foc, hover     RGB
	hasSel, hasFoc, hov bool
}

// FromRamps builds a theme from explicit colours.
func FromRamps(r Ramps) (*Theme, error) {
	t, err := Derive(Seeds{Ground: r.Grounds[Canvas], Ink: r.Ink, Accent: r.Accent,
		Success: r.Success, Warning: r.Warning, Danger: r.Danger, Info: r.Info, ANSI: r.ANSI})
	if err != nil {
		return nil, err
	}
	for g := Sunken; g < nGround; g++ {
		if r.Grounds[g] != nil {
			t.ramp[g] = RGBOf(r.Grounds[g])
		}
	}
	x := &t.exact
	x.on = true
	set := func(c color.Color, dst *RGB, ok *bool) {
		if c != nil {
			*dst, *ok = RGBOf(c), true
		}
	}
	set(r.Muted, &x.muted, &x.hasMuted)
	set(r.Faint, &x.faint, &x.hasFaint)
	set(r.Selected, &x.sel, &x.hasSel)
	set(r.Focused, &x.foc, &x.hasFoc)
	set(r.Hover, &x.hover, &x.hov)
	return t, nil
}
