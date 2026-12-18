package config

// Hover help's keys, the ones a config can bind in [keybindings.help]. They
// are read only while the explainer is up and no panel, prefix, menu, hints,
// labels, capture or review owns the keyboard. Help is a view, not a mode:
// every other key reaches the pane, so no default is a key a shell needs
// unmodified. toggle_hover_help turns it on and off. It has no default key: bind
// it by name, click the dock's ? control, or run it from the palette.
const (
	ActionToggleHoverHelp = "toggle_hover_help"
	ActionHelpNext        = "help_next"
	ActionHelpPrev        = "help_prev"
	ActionHelpDeeper      = "help_deeper"
	ActionHelpShallower   = "help_shallower"
	ActionHelpScrollUp    = "help_scroll_up"
	ActionHelpScrollDown  = "help_scroll_down"
	ActionHelpKeys        = "help_keys"
)

func getDefaultHelpKeybinds() map[string][]string {
	return map[string][]string{
		ActionHelpNext:       {"ctrl+alt+right"},
		ActionHelpPrev:       {"ctrl+alt+left"},
		ActionHelpDeeper:     {"ctrl+alt+down"},
		ActionHelpShallower:  {"ctrl+alt+up"},
		ActionHelpScrollUp:   {"ctrl+alt+pgup"},
		ActionHelpScrollDown: {"ctrl+alt+pgdown"},
		ActionHelpKeys:       {"alt+shift+h"},
	}
}
