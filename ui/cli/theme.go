package cli

import (
	"image/color"
	"os"
	"strings"

	"tuios.dev/ui/token"
)

// depth reads the colour depth from the environment, as most programs do:
// NO_COLOR turns colour off, COLORTERM says truecolor, TERM says 256.
func depth() token.Depth {
	if os.Getenv("NO_COLOR") != "" {
		return token.NoColor
	}
	switch strings.ToLower(os.Getenv("COLORTERM")) {
	case "truecolor", "24bit":
		return token.TrueColor
	}
	t := os.Getenv("TERM")
	switch {
	case t == "dumb":
		return token.NoColor
	case strings.Contains(t, "256"), strings.Contains(t, "kitty"), strings.Contains(t, "ghostty"), strings.Contains(t, "tuios"):
		return token.Color256
	}
	return token.Color16
}

const defaultAccent = "#7aa2f7"

// themer makes the theme for a terminal ground with the accent of the
// command line, KIT_ACCENT, or the default.
func themer(accent string) func(ground color.Color) *token.Fitted {
	if accent == "" {
		accent = os.Getenv("KIT_ACCENT")
	}
	acc, ok := token.ParseHex(accent)
	if !ok {
		acc = token.Hex(defaultAccent)
	}
	d := depth()
	return func(ground color.Color) *token.Fitted {
		th, err := token.Derive(token.Seeds{Ground: ground, Accent: acc})
		if err != nil {
			th = token.MustDerive(token.Seeds{Accent: token.Hex(defaultAccent)})
		}
		return th.Fit(d)
	}
}
