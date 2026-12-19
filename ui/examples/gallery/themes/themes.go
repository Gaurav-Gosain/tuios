// Package themes holds the colour seeds of the gallery themes. The
// gallery and the playground share them, and the playground needs nothing
// else of the gallery.
package themes

import (
	"image/color"

	"tuios.dev/ui/token"
)

// Theme is a named set of colour seeds.
type Theme struct {
	Name  string
	Seeds token.Seeds
}

func ansi(hex ...string) []color.Color {
	out := make([]color.Color, len(hex))
	for i, h := range hex {
		out[i] = token.Hex(h)
	}
	return out
}

// List is the themes, in the order the gallery shows them.
var List = []Theme{
	{"dark", token.Seeds{
		Ground: token.Hex("#000000"), Ink: token.Hex("#fffaf1"), Accent: token.Hex("#6b50ff"),
		Success: token.Hex("#00ffb2"), Warning: token.Hex("#ff985a"), Danger: token.Hex("#ff388b"), Info: token.Hex("#00a4ff"),
		ANSI: ansi("#000000", "#ff388b", "#00d787", "#ff985a", "#00a4ff", "#6b50ff", "#00d7d7", "#c8c8c8",
			"#6c6c6c", "#ff5fa0", "#00ffb2", "#ffb07f", "#5fc4ff", "#8f7bff", "#5fffff", "#fffaf1"),
	}},
	{"light", token.Seeds{
		Ground: token.Hex("#eff1f5"), Ink: token.Hex("#4c4f69"), Accent: token.Hex("#1e66f5"),
		Success: token.Hex("#40a02b"), Warning: token.Hex("#df8e1d"), Danger: token.Hex("#d20f39"), Info: token.Hex("#209fb5"),
		ANSI: ansi("#5c5f77", "#d20f39", "#40a02b", "#df8e1d", "#1e66f5", "#ea76cb", "#179299", "#acb0be",
			"#6c6f85", "#d20f39", "#40a02b", "#df8e1d", "#1e66f5", "#ea76cb", "#179299", "#bcc0cc"),
	}},
	{"tokyonight", token.Seeds{
		Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7"),
		Success: token.Hex("#9ece6a"), Warning: token.Hex("#e0af68"), Danger: token.Hex("#f7768e"), Info: token.Hex("#7dcfff"),
		ANSI: ansi("#15161e", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#a9b1d6",
			"#414868", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7", "#bb9af7", "#7dcfff", "#c0caf5"),
	}},
	{"mocha", token.Seeds{
		Ground: token.Hex("#1e1e2e"), Ink: token.Hex("#cdd6f4"), Accent: token.Hex("#cba6f7"),
		Success: token.Hex("#a6e3a1"), Warning: token.Hex("#f9e2af"), Danger: token.Hex("#f38ba8"), Info: token.Hex("#89b4fa"),
		ANSI: ansi("#45475a", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#bac2de",
			"#585b70", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#f5c2e7", "#94e2d5", "#a6adc8"),
	}},
}

// Index returns the index of the theme called name, or 0.
func Index(name string) int {
	for i, t := range List {
		if t.Name == name {
			return i
		}
	}
	return 0
}
