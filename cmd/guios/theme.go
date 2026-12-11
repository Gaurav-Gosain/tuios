package main

import (
	"sync/atomic"

	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
)

type palette struct {
	dark bool

	sidebar      ui.Color
	pane         ui.Color
	raised       ui.Color
	well         ui.Color
	text         ui.Color
	text4        ui.Color
	textMuted    ui.Color
	textFaint    ui.Color
	rowHover     ui.Color
	rowSelected  ui.Color
	rowSelBorder ui.Color
	rowShadow    ui.Color

	card         ui.Color
	cardBorder   ui.Color
	cardShadow   ui.Color
	cardShadow2  ui.Color
	floatShadow  ui.Color
	cardDim      ui.Color
	edge         ui.Color
	edgeHigh     ui.Color
	veil         ui.Color
	buttonBg     ui.Color
	control      ui.Color
	controlHover ui.Color
	controlLight ui.Color
	divider      ui.Color
	chip         ui.Color

	attention             ui.Color
	attnSoft              ui.Color
	focusLine             ui.Color
	attnText              ui.Color
	attnChip              ui.Color
	done                  ui.Color
	onDone                ui.Color
	danger                ui.Color
	dangerText            ui.Color
	dangerFill            ui.Color
	dangerTag             ui.Color
	accent                ui.Color
	accentSoft            ui.Color
	accentText            ui.Color
	accentFill, accentInk ui.Color
	attnFill, attnInk     ui.Color
	primBg, primFg        ui.Color
	work                  ui.Color

	overlay   ui.Color
	popover   ui.Color
	kbd       ui.Color
	kbdBorder ui.Color
}

func fromRoles(r *roles.Palette) *palette {
	return &palette{
		dark:         r.Dark,
		sidebar:      toUI(r.Sidebar),
		pane:         toUI(r.Pane),
		raised:       toUI(r.Raised),
		well:         toUI(r.Well),
		text:         toUI(r.Text),
		text4:        toUI(r.Text4),
		textMuted:    toUI(r.TextMuted),
		textFaint:    toUI(r.TextFaint),
		rowHover:     toUI(r.RowHover),
		rowSelected:  toUI(r.RowSelected),
		rowSelBorder: toUI(r.RowSelBorder),
		rowShadow:    toUI(r.RowShadow),
		card:         toUI(r.Card),
		cardBorder:   toUI(r.CardBorder),
		cardShadow:   toUI(r.CardShadow),
		cardShadow2:  toUI(r.CardShadow2),
		floatShadow:  toUI(r.FloatShadow),
		cardDim:      toUI(r.CardDim),
		edge:         toUI(r.Edge),
		edgeHigh:     toUI(r.EdgeHigh),
		veil:         toUI(r.Veil),
		buttonBg:     toUI(r.ButtonBg),
		control:      toUI(r.Control),
		controlHover: toUI(r.ControlHover),
		controlLight: toUI(r.ControlLight),
		divider:      toUI(r.Divider),
		chip:         toUI(r.Chip),
		attention:    toUI(r.Attention),
		attnSoft:     toUI(r.AttnSoft),
		focusLine:    toUI(r.FocusLine),
		attnText:     toUI(r.AttnText),
		attnChip:     toUI(r.AttnChip),
		done:         toUI(r.Done),
		onDone:       toUI(r.OnDone),
		danger:       toUI(r.Danger),
		dangerText:   toUI(r.DangerText),
		dangerFill:   toUI(r.DangerFill),
		dangerTag:    toUI(r.DangerTag),
		accent:       toUI(r.Accent),
		accentSoft:   toUI(r.AccentSoft),
		accentText:   toUI(r.AccentText),
		accentFill:   toUI(r.AccentFill),
		accentInk:    toUI(r.AccentInk),
		attnFill:     toUI(r.AttnFill),
		attnInk:      toUI(r.AttnInk),
		primBg:       toUI(r.PrimBg),
		primFg:       toUI(r.PrimFg),
		work:         toUI(r.Work),
		overlay:      toUI(r.Overlay),
		popover:      toUI(r.Popover),
		kbd:          toUI(r.Kbd),
		kbdBorder:    toUI(r.KbdBorder),
	}
}

func toUI(c roles.Color) ui.Color { return ui.Color{R: c.R, G: c.G, B: c.B, A: c.A} }

func fromUI(c ui.Color) roles.Color { return roles.Color{R: c.R, G: c.G, B: c.B, A: c.A} }

func toTerm(t *roles.Term) *terminal.Theme {
	th := &terminal.Theme{Foreground: toUI(t.Foreground), Background: toUI(t.Background), Cursor: toUI(t.Cursor),
		CursorText: toUI(t.CursorText), Selection: toUI(t.Selection), SelectionText: toUI(t.SelectionText)}
	for i, c := range t.Palette {
		th.Palette[i] = toUI(c)
	}
	return th
}

func fromTerm(th *terminal.Theme) *roles.Term {
	t := &roles.Term{Foreground: fromUI(th.Foreground), Background: fromUI(th.Background), Cursor: fromUI(th.Cursor),
		CursorText: fromUI(th.CursorText), Selection: fromUI(th.Selection), SelectionText: fromUI(th.SelectionText)}
	for i, c := range th.Palette {
		t.Palette[i] = fromUI(c)
	}
	return t
}

func contrast(a, b ui.Color) float64 { return roles.Contrast(fromUI(a), fromUI(b)) }

func awayFrom(fill, ink ui.Color, f float32) ui.Color {
	return toUI(roles.AwayFrom(fromUI(fill), fromUI(ink), f))
}

func paletteFor(c *ui.Context) *palette { return lookFor(c).pal }

func backdrop(c *ui.Context, row ui.Element) {
	l := lookFor(c)
	base := l.base
	if c.Vibrancy() {
		stops := make([]ui.GradientStop, len(base.Stops))
		for i, st := range base.Stops {
			stops[i] = ui.GradientStop{Color: st.Color.Alpha(0.95), At: st.At}
		}
		base.Stops = stops
	}
	c.Root().LinearGradient(base)
	row.LinearGradient(l.glow)
}

type look struct {
	term       *terminal.Theme
	pal        *palette
	base, glow ui.LinearGradient
}

type looks struct {
	key         string
	light, dark *look
}

var currentLooks atomic.Pointer[looks]

func (a *App) looks() *looks {
	key := a.themeKey()
	if l := currentLooks.Load(); l != nil && l.key == key {
		return l
	}
	l := &looks{key: key, light: lookNamed(a.set.LightTheme, false), dark: lookNamed(a.set.DarkTheme, true)}
	currentLooks.Store(l)
	return l
}

func lookFor(c *ui.Context) *look {
	dark := c.Theme().Dark
	l := currentLooks.Load()
	switch {
	case l == nil:
		return ownLook(dark)
	case dark:
		return l.dark
	}
	return l.light
}

func lookNamed(name string, dark bool) *look {
	if l := tuiosLook(themeID(name, dark)); l != nil {
		return l
	}
	return ownLook(dark)
}

var ownLooks = func() [2]*look {
	var both [2]*look
	for i := range both {
		th, p, ground := roles.Tilly(i == 1)
		g := toUI(ground)
		both[i] = &look{term: toTerm(th), pal: fromRoles(p), glow: glowOf(g.Alpha(0)),
			base: ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{{Color: g, At: 0}, {Color: g, At: 1}}}}
	}
	return both
}()

func ownLook(dark bool) *look { return ownLooks[b2i(dark)] }

func glowOf(c ui.Color) ui.LinearGradient {
	return ui.LinearGradient{Angle: 225, Oklab: true, Stops: []ui.GradientStop{{Color: c, At: 0}, {Color: c.Alpha(0), At: 0.5}}}
}

func ghosttyLook(th *terminal.Theme) *look {
	p, accent, ground := roles.Look(fromTerm(th))
	g := toUI(ground)
	return &look{term: th, pal: fromRoles(p),
		base: ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{{Color: g, At: 0}, {Color: g, At: 1}}},
		glow: glowOf(toUI(accent).Alpha(0)),
	}
}

func pressedQuiet(pal *palette) ui.Color { return pal.rowHover.Mix(pal.text, 0.1) }
