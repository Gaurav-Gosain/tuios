package term

import (
	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
)

// Themes returns the terminal colors of the tuios themes light and dark,
// with the Dusk colors where a theme is unknown.
func Themes(light, dark string) (l, d *terminal.Theme) {
	return themeOf(light, false), themeOf(dark, true)
}

func themeOf(id string, dark bool) *terminal.Theme {
	t, ok := roles.FromTheme(id)
	if !ok {
		t, _, _ = roles.Tilly(dark)
	}
	p, night := theme.PalettesOf(theme.DefaultHue, theme.DefaultAccent)
	if dark {
		p = night
	}
	bg := color(t.Background)
	if !ok {
		bg = p.Pane
	}
	th := &terminal.Theme{Foreground: color(t.Foreground), Background: bg, Cursor: color(t.Cursor),
		CursorText: color(t.CursorText), Selection: color(t.Selection), SelectionText: color(t.SelectionText),
		Search: p.Text3, SearchText: p.Base, SearchSelected: p.Accent, SearchSelectedText: p.AccentInk}
	for i, c := range t.Palette {
		th.Palette[i] = color(c)
	}
	return th
}

func color(c roles.Color) s.Color {
	if c.A == 255 {
		return s.RGB(c.R, c.G, c.B)
	}
	return s.RGBA(c.R, c.G, c.B, float32(c.A)/255)
}

// SetThemes gives every pane, and the panes made later, the colors light
// and dark.
func (ps *Panes) SetThemes(light, dark *terminal.Theme) {
	ps.light, ps.dark = light, dark
	for _, p := range ps.m {
		p.setThemes(light, dark)
	}
}

func (p *Pane) setThemes(light, dark *terminal.Theme) {
	p.themeMu.Lock()
	p.light, p.dark = light, dark
	p.themeMu.Unlock()
	if t := p.term.Peek(); t != nil {
		t.SetTheme(light, dark)
	}
}

func (p *Pane) themes() (light, dark *terminal.Theme) {
	p.themeMu.Lock()
	defer p.themeMu.Unlock()
	return p.light, p.dark
}
