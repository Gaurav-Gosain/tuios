package config

import (
	"strings"

	"tuios.dev/ui/token"
)

// StyleConfig is the [style] section: the shape of menus, popups, dialogs,
// pickers and toasts. Preset picks a whole style. Each other key changes one
// part of it, and an empty key keeps what the preset says.
type StyleConfig struct {
	// Preset is card, hairline, slab or classic (default: card).
	Preset string `toml:"preset"`
	// Border is none, hairline, rounded or spine.
	Border string `toml:"border"`
	// Selection is fill, bar, text or pill.
	Selection string `toml:"selection"`
	// Separators is dashed, solid or blank.
	Separators string `toml:"separators"`
	// Padding is compact, normal or roomy.
	Padding string `toml:"padding"`
	// Keys is text or chips.
	Keys string `toml:"keys"`
	// Title is tab, edge, accent or plain.
	Title string `toml:"title"`
}

// The values each [style] key takes. An empty value keeps the preset's.
var (
	StylePresets    = []string{"card", "hairline", "slab", "classic"}
	StyleBorders    = []string{"", "none", "hairline", "rounded", "spine"}
	StyleSelections = []string{"", "fill", "bar", "text", "pill"}
	StyleSeparators = []string{"", "dashed", "solid", "blank"}
	StylePaddings   = []string{"", "compact", "normal", "roomy"}
	StyleKeys       = []string{"", "text", "chips"}
	StyleTitles     = []string{"", "tab", "edge", "accent", "plain"}
)

// StyleClassic is the preset that draws the panels as they were before
// styles.
const StyleClassic = "classic"

// DefaultStylePreset is the preset a config with no [style] section gets.
const DefaultStylePreset = "card"

// StyleLook is the look the [style] settings in s ask for: the preset, with
// each key that is set laid over it. Frame panels and the screen reader keep
// the classic panels: a frame around each panel, and a › on the selected row
// that a screen reader can read.
func (s *Settings) StyleLook() token.Look {
	if s.FramePanels || s.ScreenReader {
		return token.Look{}
	}
	l, ok := token.LookNamed(s.StylePreset)
	if !ok && !strings.EqualFold(strings.TrimSpace(s.StylePreset), StyleClassic) {
		l, _ = token.LookNamed(DefaultStylePreset)
	}
	custom := false
	set := func(v string, names []string, apply func(i int)) {
		v = strings.ToLower(strings.TrimSpace(v))
		for i, n := range names {
			if n != "" && n == v {
				apply(i)
				custom = true
				return
			}
		}
	}
	set(s.StyleBorder, StyleBorders, func(i int) {
		l.Edge = [...]token.Edge{0, token.EdgeNone, token.EdgeHairline, token.EdgeRounded, token.EdgeSpine}[i]
	})
	set(s.StyleSelection, StyleSelections, func(i int) {
		l.Select = [...]token.Select{0, token.SelectFill, token.SelectBar, token.SelectText, token.SelectPill}[i]
	})
	set(s.StyleSeparators, StyleSeparators, func(i int) {
		l.Rule = [...]token.Rule{0, token.RuleDashed, token.RuleSolid, token.RuleBlank}[i]
	})
	set(s.StylePadding, StylePaddings, func(i int) {
		l.Pad = [...]token.Pad{0, token.PadCompact, token.PadNormal, token.PadRoomy}[i]
	})
	set(s.StyleKeys, StyleKeys, func(i int) {
		l.Keys = [...]token.Keys{0, token.KeysText, token.KeysChips}[i]
	})
	set(s.StyleTitle, StyleTitles, func(i int) {
		l.Title = [...]token.Title{0, token.TitleTab, token.TitleEdge, token.TitleAccent, token.TitlePlain}[i]
	})
	if custom {
		l.Name = ""
	}
	return l
}
