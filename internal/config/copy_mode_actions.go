package config

import (
	"fmt"
	"maps"
	"slices"
)

// The actions that enter copy mode and open its search prompt in one key, the
// way tmux does it with "copy-mode \; send-keys ?". They have no default key.
// Bind them in any section, for example prefix_mode or global.
const (
	ActionCopyModeSearchForward  = "copy_mode_search_forward"
	ActionCopyModeSearchBackward = "copy_mode_search_backward"
)

// The copy-mode motions, in [keybindings.copy_mode]. They are live only while
// a pane is in copy mode: in normal mode they move the cursor, and in a visual
// selection they move the selection's end with it. A count typed before the
// key repeats a motion that steps (3j), and is the line number for
// copy_mode_bottom (10G). The line end and ^ go to the last and first
// nonblank characters of the row, not to the pane edge.
//
// A few keys run these motions without being bindings, and copy mode reads
// them itself, with gg, the search keys and the selection keys: 0 (after a
// count it is a digit), ctrl+b (the default leader, read where copy mode comes
// before the leader), and ^, $, w and b. The four line and word actions were
// bindable before the other motions, for extra keys beside those fixed vim
// keys, and a config that lists their keys must not lose the vim key.
const (
	ActionCopyModeLeft                 = "copy_mode_left"
	ActionCopyModeRight                = "copy_mode_right"
	ActionCopyModeUp                   = "copy_mode_up"
	ActionCopyModeDown                 = "copy_mode_down"
	ActionCopyModeLineStart            = "copy_mode_line_start"
	ActionCopyModeFirstNonBlank        = "copy_mode_first_nonblank"
	ActionCopyModeLineEnd              = "copy_mode_line_end"
	ActionCopyModeWordForward          = "copy_mode_word_forward"
	ActionCopyModeWordBackward         = "copy_mode_word_backward"
	ActionCopyModeWordEnd              = "copy_mode_word_end"
	ActionCopyModeBigWordForward       = "copy_mode_big_word_forward"
	ActionCopyModeBigWordBackward      = "copy_mode_big_word_backward"
	ActionCopyModeBigWordEnd           = "copy_mode_big_word_end"
	ActionCopyModeHalfPageUp           = "copy_mode_half_page_up"
	ActionCopyModeHalfPageDown         = "copy_mode_half_page_down"
	ActionCopyModePageUp               = "copy_mode_page_up"
	ActionCopyModePageDown             = "copy_mode_page_down"
	ActionCopyModeBottom               = "copy_mode_bottom"
	ActionCopyModeScreenTop            = "copy_mode_screen_top"
	ActionCopyModeScreenMiddle         = "copy_mode_screen_middle"
	ActionCopyModeScreenBottom         = "copy_mode_screen_bottom"
	ActionCopyModeParagraphUp          = "copy_mode_paragraph_up"
	ActionCopyModeParagraphDown        = "copy_mode_paragraph_down"
	ActionCopyModeMatchingBracket      = "copy_mode_matching_bracket"
	ActionCopyModeRepeatCharSearch     = "copy_mode_repeat_char_search"
	ActionCopyModeRepeatCharSearchBack = "copy_mode_repeat_char_search_back"
)

// The copy-mode commands, in [keybindings.copy_mode]: the keys that select,
// copy, search and leave. Each has the vim key as its default. A config that
// gives an action other keys takes the vim key away from it, and the key then
// does nothing in copy mode. ActionCopyModeSearchForward and
// ActionCopyModeSearchBackward are in the table too: inside copy mode they
// open the search prompt.
//
// ActionCopyModeCancel leaves copy mode, and from a selection it ends the
// selection. ActionCopyModeTop goes to the first line. It has no default
// key: g typed two times does the same.
const (
	ActionCopyModeSelect         = "copy_mode_select"
	ActionCopyModeSelectLine     = "copy_mode_select_line"
	ActionCopyModeSelectBlock    = "copy_mode_select_block"
	ActionCopyModeSwapEnds       = "copy_mode_swap_ends"
	ActionCopyModeYank           = "copy_mode_yank"
	ActionCopyModeCancel         = "copy_mode_cancel"
	ActionCopyModeTerminal       = "copy_mode_terminal"
	ActionCopyModeSearchNext     = "copy_mode_search_next"
	ActionCopyModeSearchPrevious = "copy_mode_search_previous"
	ActionCopyModeClearSearch    = "copy_mode_clear_search"
	ActionCopyModeFindChar       = "copy_mode_find_char"
	ActionCopyModeFindCharBack   = "copy_mode_find_char_back"
	ActionCopyModeTillChar       = "copy_mode_till_char"
	ActionCopyModeTillCharBack   = "copy_mode_till_char_back"
	ActionCopyModeTop            = "copy_mode_top"
)

// ActionCopyModePromptPrevious and ActionCopyModePromptNext move the cursor
// to the start of the previous or next prompt that the shell marked with
// OSC 133. A count moves that many prompts. In a view with no marks they do
// nothing.
const (
	ActionCopyModePromptPrevious = "copy_mode_prompt_previous"
	ActionCopyModePromptNext     = "copy_mode_prompt_next"
)

// ActionCopyModeSetMark waits for a letter and keeps the cursor position
// under it. ActionCopyModeJumpMark waits for a letter and moves the cursor
// back to that position. The marks of a pane last while the pane lives.
const (
	ActionCopyModeSetMark  = "copy_mode_set_mark"
	ActionCopyModeJumpMark = "copy_mode_jump_mark"
)

// ActionCopyModeAppend adds the selection to the end of the newest paste
// buffer, and puts the whole buffer on the clipboard. A line selection added
// to a buffer with no newline at its end starts on a new line.
const ActionCopyModeAppend = "copy_mode_append"

// ActionCopyModeExit leaves copy mode and gives the pane the keyboard back,
// as q and esc do. From a selection it copies the selection first, as y
// does. It is on enter by default, as tmux's copy-mode-vi has it (issue
// 1637). In the search prompt enter still runs the search. Set it to [] for
// the old behaviour, where enter does nothing in copy mode.
const ActionCopyModeExit = "copy_mode_exit"

// ActionCopyModeSinglePane leaves multi copy mode and keeps copy mode on the
// focused pane only, with its cursor and selection. The other panes of the
// set leave copy mode. ActionCopyModeAllPanes goes the other way: from copy
// mode on one pane of a multifocus set, it puts the whole set in multi copy
// mode, and the focused pane keeps its cursor and selection (#2402).
const (
	ActionCopyModeSinglePane = "copy_mode_single_pane"
	ActionCopyModeAllPanes   = "copy_mode_all_panes"
)

// ActionEditScrollback writes the focused pane's scrollback to a file and
// opens it in the editor. It is bound after the leader and in copy mode.
const ActionEditScrollback = "edit_scrollback"

// ActionCopyLastOutput copies what the focused pane's last finished command
// printed, read between its OSC 133 C and D marks, to the clipboard.
const ActionCopyLastOutput = "copy_last_output"

// ActionHints labels the text on the pane for copying, as the leader and F
// do. It is bound in copy mode too, where the labels go on the scrolled-back
// view the person is reading.
const ActionHints = "hints"

// ActionCopyMode starts copy mode over the text in the quick look preview,
// inside the file. It is the quick_look_inside binding for what the leader
// and [ do for a pane.
const ActionCopyMode = "copy_mode"

// ActionClearScrollback clears the focused pane's scrollback and the rows
// above its prompt, as cmd+k does in Ghostty and iTerm2. It has no default
// key: the host terminal takes cmd+k for itself unless told not to. Bind it
// in any section, global for a key that works while typing.
const ActionClearScrollback = "clear_scrollback"

var copyModeFixedKeys = map[string]bool{
	"0": true, "^": true, "$": true, "w": true, "b": true,
	"g": true, "ctrl+b": true,
	"Y": true, "c": true,
	"ctrl+c": true, "tab": true,
}

// CopyModeFixedKey reports whether copy mode reads key itself. A focus key
// on one of them keeps its copy-mode meaning while a pane is in copy mode.
func CopyModeFixedKey(key string) bool {
	return copyModeFixedKeys[key] || len(key) == 1 && key[0] >= '0' && key[0] <= '9'
}

// CopyModeProblem is a [keybindings.copy_mode] key that another copy-mode key
// also uses.
type CopyModeProblem struct {
	Action  string `json:"action"`
	Key     string `json:"key"`
	Problem string `json:"problem"`
	// Override is a key copy mode reads itself, taken on purpose by the
	// binding. The binding works, so it is reported by the doctor and not
	// warned about at startup. A key a copy pipe also uses is not an override:
	// the binding never runs.
	Override bool `json:"override,omitempty"`
}

// CopyModeProblems lists the [keybindings.copy_mode] keys that a copy pipe
// entry or one of copy mode's own keys also uses, by action and then key.
// validateCopyModeKeys warns with it at load, and the doctor prints it.
func (k *KeybindingsConfig) CopyModeProblems() []CopyModeProblem {
	var out []CopyModeProblem
	for _, action := range slices.Sorted(maps.Keys(k.CopyMode)) {
		for _, key := range k.CopyMode[action] {
			canon := CanonicalKey(key)
			_, piped := k.CopyPipeFor(canon)
			switch {
			case canon == "", piped && copyModeCommandDefault(action, canon):
				continue
			case piped:
				out = append(out, CopyModeProblem{Action: action, Key: key, Problem: fmt.Sprintf(
					"A [[keybindings.copy_pipe]] entry uses the key %s. The copy pipe runs, and %s does not. Use a different key.", key, action)})
			case CopyModeFixedKey(canon):
				out = append(out, CopyModeProblem{Action: action, Key: key, Override: true, Problem: fmt.Sprintf(
					"Copy mode uses the key %s. This binding takes the key from copy mode. Use a different key, for example home or end.", key)})
			}
		}
	}
	return out
}

func fillCopyModeDefaults(user, defaults map[string][]string) []YieldedDefault {
	taken := map[string]string{}
	set := map[string]bool{}
	for action, keys := range user {
		set[action] = true
		for _, key := range keys {
			taken[CanonicalKey(key)] = action
		}
	}
	fillMapDefaults(user, defaults)
	var out []YieldedDefault
	for _, action := range slices.Sorted(maps.Keys(user)) {
		keys := user[action]
		if set[action] || len(keys) == 0 || !copyModeCommandDefault(action, CanonicalKey(keys[0])) {
			continue
		}
		user[action] = slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
			by, ok := taken[CanonicalKey(key)]
			if ok {
				out = append(out, YieldedDefault{Section: SectionCopyMode, Action: action, Key: key, TakenBy: by})
			}
			return ok
		})
	}
	return out
}

func copyModeCommandDefault(action, key string) bool {
	switch action {
	case ActionCopyModeSelect, ActionCopyModeSelectLine, ActionCopyModeSelectBlock, ActionCopyModeSwapEnds,
		ActionCopyModeYank, ActionCopyModeCancel, ActionCopyModeTerminal,
		ActionCopyModeSearchForward, ActionCopyModeSearchBackward, ActionCopyModeSearchNext,
		ActionCopyModeSearchPrevious, ActionCopyModeClearSearch,
		ActionCopyModeFindChar, ActionCopyModeFindCharBack, ActionCopyModeTillChar, ActionCopyModeTillCharBack:
		return slices.Contains(getDefaultCopyModeKeybinds()[action], key)
	}
	return false
}

func validateCopyModeKeys(cfg *UserConfig, result *ValidationResult) {
	for _, p := range cfg.Keybindings.CopyModeProblems() {
		if p.Override {
			continue
		}
		result.Warnings = append(result.Warnings, ValidationError{Field: "keybindings.copy_mode." + p.Action, Key: p.Key, Message: p.Problem})
	}
}

func getDefaultCopyModeKeybinds() map[string][]string {
	return map[string][]string{
		ActionCopyModeLeft:                 {"h", "left"},
		ActionCopyModeRight:                {"l", "right"},
		ActionCopyModeUp:                   {"k", "up"},
		ActionCopyModeDown:                 {"j", "down"},
		ActionCopyModeLineStart:            {"home"},
		ActionCopyModeLineEnd:              {"end"},
		ActionCopyModeWordForward:          {"shift+right"},
		ActionCopyModeWordBackward:         {"shift+left"},
		ActionCopyModeWordEnd:              {"e"},
		ActionCopyModeBigWordForward:       {"W"},
		ActionCopyModeBigWordBackward:      {"B"},
		ActionCopyModeBigWordEnd:           {"E"},
		ActionCopyModeHalfPageUp:           {"ctrl+u"},
		ActionCopyModeHalfPageDown:         {"ctrl+d"},
		ActionCopyModePageUp:               {"pgup"},
		ActionCopyModePageDown:             {"ctrl+f", "pgdown"},
		ActionCopyModeBottom:               {"G"},
		ActionCopyModeScreenTop:            {"H"},
		ActionCopyModeScreenMiddle:         {"M"},
		ActionCopyModeScreenBottom:         {"L"},
		ActionCopyModeParagraphUp:          {"{"},
		ActionCopyModeParagraphDown:        {"}"},
		ActionCopyModeMatchingBracket:      {"%"},
		ActionCopyModeRepeatCharSearch:     {";"},
		ActionCopyModeRepeatCharSearchBack: {","},
		ActionCopyModeExit:                 {"enter"},
		ActionCopyModeSinglePane:           {"O"},
		ActionCopyModeAllPanes:             {"A"},
		ActionEditScrollback:               {"ctrl+g"},
		ActionHints:                        {"s"},
		ActionCopyModeSelect:               {"v"},
		ActionCopyModeSelectLine:           {"V"},
		ActionCopyModeSelectBlock:          {"ctrl+v"},
		ActionCopyModeSwapEnds:             {"o"},
		ActionCopyModeYank:                 {"y"},
		ActionCopyModeCancel:               {"q", "esc"},
		ActionCopyModeTerminal:             {"i"},
		ActionCopyModeSearchForward:        {"/"},
		ActionCopyModeSearchBackward:       {"?"},
		ActionCopyModeSearchNext:           {"n"},
		ActionCopyModeSearchPrevious:       {"N"},
		ActionCopyModeClearSearch:          {"ctrl+l"},
		ActionCopyModeFindChar:             {"f"},
		ActionCopyModeFindCharBack:         {"F"},
		ActionCopyModeTillChar:             {"t"},
		ActionCopyModeTillCharBack:         {"T"},
		ActionCopyModePromptPrevious:       {"["},
		ActionCopyModePromptNext:           {"]"},
		ActionCopyModeSetMark:              {"m"},
		ActionCopyModeJumpMark:             {"'", "`"},
		ActionCopyModeAppend:               {"a"},
	}
}
