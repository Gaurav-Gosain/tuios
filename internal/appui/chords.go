package appui

import (
	"slices"
	"strings"
)

// DefaultChords is the [keybindings.mobile] table for a hardware keyboard
// (KEYMAPS.md): action id to the chords that run it. The ids are those of
// the keybind registry, and each chord is the Linux key of the same id in
// [keybindings.gui], so a person who knows guios knows the phone. Android
// keeps Meta chords for itself, so none uses Meta.
var DefaultChords = map[string][]string{
	"gui_inbox":             {"ctrl+shift+a"},
	"prefix_next_attention": {"ctrl+shift+j"},
	"next_window":           {"ctrl+tab"},
	"prev_window":           {"ctrl+shift+tab"},
	"next_session":          {"ctrl+shift+]"},
	"prev_session":          {"ctrl+shift+["},
	"gui_find":              {"ctrl+shift+f"},
	"gui_copy":              {"ctrl+shift+c"},
	"gui_paste":             {"ctrl+shift+v"},
	"gui_font_bigger":       {"ctrl+="},
	"gui_font_smaller":      {"ctrl+-"},
	"gui_font_reset":        {"ctrl+0"},
	"open_settings":         {"ctrl+,"},
	"gui_toggle_keybar":     {"ctrl+shift+k"},
}

// ChordDescriptions names the chord actions that only the phone has.
var ChordDescriptions = map[string]string{
	"gui_toggle_keybar": "Show or hide the key bar",
}

// NormalizeChord spells a chord the one way a table compares: the
// modifiers ctrl, alt and shift in that order, then the key, in lower case.
// It returns "" for a chord with no key.
func NormalizeChord(chord string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(chord)), "+")
	key := parts[len(parts)-1]
	if key == "" && len(parts) > 1 {
		key = "+"
		parts = parts[:len(parts)-1]
	}
	if key == "" {
		return ""
	}
	var ctrl, alt, shift bool
	for _, m := range parts[:len(parts)-1] {
		switch strings.TrimSpace(m) {
		case "ctrl", "control", "mod":
			ctrl = true
		case "alt", "opt", "option":
			alt = true
		case "shift":
			shift = true
		}
	}
	return ChordOf(ctrl, alt, shift, key)
}

// ChordOf spells a chord from its modifiers and its key name.
func ChordOf(ctrl, alt, shift bool, key string) string {
	var b strings.Builder
	if ctrl {
		b.WriteString("ctrl+")
	}
	if alt {
		b.WriteString("alt+")
	}
	if shift {
		b.WriteString("shift+")
	}
	b.WriteString(strings.ToLower(key))
	return b.String()
}

// ChordAction is the action a chord runs by table, or "" for none.
func ChordAction(table map[string][]string, chord string) string {
	chord = NormalizeChord(chord)
	if chord == "" {
		return ""
	}
	ids := make([]string, 0, len(table))
	for id := range table {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for _, k := range table[id] {
			if NormalizeChord(k) == chord {
				return id
			}
		}
	}
	return ""
}
