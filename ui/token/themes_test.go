package token

var testThemes = []struct {
	name string
	s    Seeds
}{
	{"tokyonight", Seeds{Ground: Hex("#1a1b26"), Ink: Hex("#c0caf5"), Accent: Hex("#7aa2f7")}},
	{"latte", Seeds{Ground: Hex("#eff1f5"), Ink: Hex("#4c4f69"), Accent: Hex("#8839ef")}},
	{"black", Seeds{Ground: Hex("#000000"), Ink: Hex("#e6e6e6"), Accent: Hex("#ff8a3d")}},
	{"gruvbox", Seeds{Ground: Hex("#282828"), Ink: Hex("#ebdbb2"), Accent: Hex("#fabd2f")}},
	{"solarized-light", Seeds{Ground: Hex("#fdf6e3"), Ink: Hex("#657b83"), Accent: Hex("#268bd2")}},
	{"paper", Seeds{Ground: Hex("#d8d8d0"), Accent: Hex("#5a6cff")}},
	{"defaults", Seeds{Accent: Hex("#7aa2f7")}},
}
