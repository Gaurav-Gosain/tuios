package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/fonts"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
)

func raised(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return ring(e, pal.edgeHigh)
	}
	return shadowSm(e)
}

func paned(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return ring(e, pal.edge)
	}
	return e.Border(0.5, hairline(pal)).InsetShadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.063))
}

func hairline(pal *palette) ui.Color {
	if pal.dark {
		return pal.edge
	}
	return ui.RGBA(0, 0, 0, 0.106)
}

func chosen(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return e
	}
	return shadowSm(e)
}

func menu(e ui.Element, pal *palette) ui.Element {
	return floating(e.Background(pal.popover), pal)
}

func floating(e ui.Element, pal *palette) ui.Element {
	if pal.dark {
		return ring(e, pal.edgeHigh)
	}
	return e.Shadow(0, 24, 60, -16, ui.RGBA(20, 20, 30, 0.22)).Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, 0.06))
}

func ring(e ui.Element, c ui.Color) ui.Element { return e.InsetShadow(0, 0, 0, 1, c) }

func shadowSm(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 2, 0, ui.RGBA(20, 20, 30, 0.06)).Shadow(0, 4, 14, -4, ui.RGBA(20, 20, 30, 0.10)).
		Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, 0.05))
}

func face(e ui.Element, _ *palette, bg ui.Color) ui.Element { return e.Background(bg) }

func button(c *ui.Context, key, label, keys string, primary bool, pal *palette) bool {
	return sizedButton(c, key, label, keys, primary, hControl, rControl, pal)
}

func fieldButton(c *ui.Context, key, label string, primary bool, pal *palette) bool {
	return sizedButton(c, key, label, "", primary, controlH+2, rControl, pal)
}

func sizedButton(c *ui.Context, key, label, keys string, primary bool, height, radius float32, pal *palette) bool {
	return sizedButtonAt(c, key, label, keys, primary, height, radius, pal, false)
}

func sizedButtonAt(c *ui.Context, key, label, keys string, primary bool, height, radius float32, pal *palette, focus bool) bool {
	kind := btnSecondary
	if primary {
		kind = btnPrimary
	}
	return kindButton(c, key, label, keys, kind, height, radius, pal, focus)
}

const (
	btnSecondary = iota
	btnPrimary
	btnDanger
)

func kindButton(c *ui.Context, key, label, keys string, kind int, height, radius float32, pal *palette, focus bool) bool {
	return kindButtonEl(c, key, label, keys, kind, height, radius, pal, focus, nil)
}

func kindButtonEl(c *ui.Context, key, label, keys string, kind int, height, radius float32, pal *palette, focus bool, bind func(ui.Element)) bool {
	pad := float32(sp3)
	if height < hControl {
		pad = 10
	}
	b := ui.ButtonBase(c.Key(key)).Height(height).Padding(0, pad).Gap(6).Radius(radius).AlignItems(ui.Center).Shrink(0).Label(label)
	if focus {
		b.AutoFocus()
	}
	if bind != nil {
		bind(b)
	}
	bg, fg := pal.control, pal.text
	switch kind {
	case btnPrimary:
		bg, fg = pal.primBg, pal.primFg
	case btnDanger:
		bg, fg = pal.dangerFill, ui.Hex("#ffffff")
	}
	switch {
	case b.Pressed() && kind == btnPrimary:
		bg = awayFrom(bg, fg, roles.PressStep)
	case b.Pressed():
		bg = bg.Mix(ui.Hex("#000000"), 0.08)
	case b.Hovered() && kind == btnDanger:
		bg = bg.Mix(ui.Hex("#000000"), 0.08)
	case b.Hovered() && kind == btnPrimary:
		bg = awayFrom(bg, fg, roles.HoverStep)
	case b.Hovered() && kind != btnSecondary:
		bg = bg.Mix(ui.Hex("#ffffff"), 0.08)
	case b.Hovered():
		bg = pal.controlHover
	}
	face(b, pal, b.AnimateColor("bg", bg, ui.Animation{Duration: dPress})).TextColor(fg)
	b.Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).SingleLine()
		if keys != "" {
			ui.Text(c, keys).FontSize(fsSmall).TextColor(hintOn(fg, bg)).SingleLine()
		}
	})
	return b.Clicked()
}

func hintOn(fg, bg ui.Color) ui.Color {
	for a := float32(0.55); a < 1; a += 0.05 {
		if contrast(fg.Alpha(a).Over(bg), bg) >= 4.5 {
			return fg.Alpha(a)
		}
	}
	return fg
}

func borderless(c *ui.Context, pal *palette) *ui.Theme {
	t := *c.Theme()
	t.Accent = pal.accent
	t.Selection = pal.accent.Alpha(0.25)
	t.Border = ui.Transparent
	t.Surface = pal.control
	t.SurfaceHover = pal.controlHover
	t.SurfacePressed = pal.controlHover.Mix(pal.text, 0.06)
	t.Inverse, t.InverseText = pal.popover, pal.text
	if pal.dark {
		t.Inverse = pal.popover.Mix(pal.text, 0.06)
	}
	t.Warning, t.Success, t.Danger = pal.attention, pal.done, pal.danger
	if uiFontLoaded {
		t.Font = fonts.UI
	}
	return &t
}

func toggle(c *ui.Context, on *bool, pal *palette) ui.Element {
	sw := ui.SwitchBase(c, on).Size(38, 22).Radius(11).Padding(2).Shrink(0)
	track := pal.text.Alpha(0.14)
	if pal.dark {
		track = ui.RGBA(255, 255, 255, 0.2)
	}
	knob := ui.Hex("#ffffff")
	if *on {
		track = pal.text
		if pal.dark {
			knob = pal.card
		}
	}
	sw.Background(sw.AnimateColor("track", track, ui.Animation{Duration: dToggle}))
	x := sw.AnimateTo("knob", b2f(*on)*16, ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.15}})
	sw.Children(func() {
		ui.Box(c).Size(18, 18).Radius(9).Background(sw.AnimateColor("knob-bg", knob, ui.Animation{Duration: dToggle})).Translate(x, 0).
			Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.22)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06))
	})
	return sw
}
