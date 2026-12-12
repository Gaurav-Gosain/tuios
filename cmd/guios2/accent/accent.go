// Package accent names the colours a session or a pane can take: the
// twelve colours of the terminal theme's palette, by name, so that the
// colour follows the theme. A value can also be a hex colour.
package accent

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
)

// Names are the colours a menu offers, in order.
var Names = []string{
	"red", "green", "yellow", "blue", "magenta", "cyan",
	"bright red", "bright green", "bright yellow", "bright blue", "bright magenta", "bright cyan",
}

var slots = map[string]int{"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "purple": 5, "cyan": 6, "white": 7}

var labels = map[string]func() string{
	"black": locales.ColourBlack, "red": locales.ColourRed, "green": locales.ColourGreen, "yellow": locales.ColourYellow,
	"blue": locales.ColourBlue, "magenta": locales.ColourMagenta, "purple": locales.ColourMagenta, "cyan": locales.ColourCyan,
	"white": locales.ColourWhite,
}

func key(v string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_':
			return -1
		}
		return r
	}, strings.ToLower(strings.TrimSpace(v)))
}

// Same tells whether two values name one colour.
func Same(a, b string) bool { return key(a) == key(b) }

// Label returns what a menu calls a colour.
func Label(v string) string {
	k := key(v)
	if rest, ok := strings.CutPrefix(k, "bright"); ok {
		if l := labels[rest]; l != nil {
			return locales.ColourBright(strings.ToLower(l()))
		}
	}
	if l := labels[k]; l != nil {
		return l()
	}
	return strings.TrimSpace(v)
}

func slot(v string) (int, bool) {
	k := key(v)
	bright := strings.HasPrefix(k, "bright")
	if bright {
		k = k[len("bright"):]
	}
	n, ok := slots[k]
	if bright {
		n += 8
	}
	return n, ok
}

// Color returns the colour a value shows in the tuios theme themeID.
func Color(themeID, v string) (s.Color, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return s.Color{}, false
	}
	if n, ok := slot(v); ok {
		t, ok := roles.FromTheme(themeID)
		if !ok {
			return s.Color{}, false
		}
		c := t.Palette[n]
		return s.RGB(c.R, c.G, c.B), true
	}
	if c, err := s.ParseHex(v); err == nil {
		return c, true
	}
	return s.Color{}, false
}

// Choices returns the colours of Names with their swatches in a theme.
func Choices(themeID string) []menu.Choice {
	out := make([]menu.Choice, 0, len(Names))
	for _, n := range Names {
		c, ok := Color(themeID, n)
		out = append(out, menu.Choice{Name: n, Label: Label(n), Color: c, Has: ok})
	}
	return out
}

// Submenu adds the colour submenu of a session or a pane to m, current
// checked. set runs with the colour chosen, "" for none.
func Submenu(m *ui.Menu, themeID, current string, set func(string)) *ui.MenuItem {
	cur := ""
	for _, n := range Names {
		if Same(n, current) {
			cur = n
		}
	}
	if cur == "" {
		cur = strings.TrimSpace(current)
	}
	return menu.Colors(m, locales.AccentMenu(), locales.AccentNone(), cur, Choices(themeID), set)
}
