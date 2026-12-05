package termview

import (
	"strings"
	"unicode/utf8"

	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// BarKind says what a key bar button does.
type BarKind int

// The kinds of key bar button.
const (
	// SendKey sends a key to the pane.
	SendKey BarKind = iota
	// LatchMod latches a modifier for the next key.
	LatchMod
	// RunAction runs a tuios action, by its id in the keybind registry.
	RunAction
)

// BarKey is one button of the key bar.
type BarKey struct {
	// Entry is the button as config.toml names it: send:KEY, modifier:M or
	// an action id.
	Entry string
	Label string
	Kind  BarKind
	Key   vt.KeyPressEvent
	Mod   Mods
	// Action is the action id of a RunAction button.
	Action string
}

// BarAction is an action button's id and label, as the action table gives
// it (config.MobileCommands).
type BarAction struct {
	Action, Label string
}

// DefaultBarKeys are the keys a phone keyboard lacks, in the bar's order.
var DefaultBarKeys = []string{
	"send:esc", "send:tab", "modifier:ctrl", "modifier:alt",
	"send:up", "send:down", "send:left", "send:right", "send:ctrl+c",
	"send:home", "send:end", "send:pgup", "send:pgdown",
}

// DefaultBar is DefaultBarKeys, then a button for each of actions.
func DefaultBar(actions []BarAction) []BarKey {
	bar := make([]BarKey, 0, len(DefaultBarKeys)+len(actions))
	for _, e := range DefaultBarKeys {
		k, err := ParseBarKey(e)
		if err == nil {
			bar = append(bar, k)
		}
	}
	for _, a := range actions {
		bar = append(bar, BarKey{Entry: a.Action, Label: a.Label, Kind: RunAction, Action: a.Action})
	}
	return bar
}

var barKeyNames = map[string]struct {
	code  rune
	label string
}{
	"esc": {vt.KeyEscape, "esc"}, "tab": {vt.KeyTab, "tab"}, "enter": {vt.KeyEnter, "enter"},
	"backspace": {vt.KeyBackspace, "bksp"}, "space": {vt.KeySpace, "space"},
	"up": {vt.KeyUp, "up"}, "down": {vt.KeyDown, "down"}, "left": {vt.KeyLeft, "left"}, "right": {vt.KeyRight, "right"},
	"home": {vt.KeyHome, "home"}, "end": {vt.KeyEnd, "end"}, "pgup": {vt.KeyPgUp, "pgup"}, "pgdown": {vt.KeyPgDown, "pgdn"},
	"delete": {vt.KeyDelete, "del"}, "insert": {vt.KeyInsert, "ins"},
	"f1": {vt.KeyF1, "F1"}, "f2": {vt.KeyF2, "F2"}, "f3": {vt.KeyF3, "F3"}, "f4": {vt.KeyF4, "F4"},
	"f5": {vt.KeyF5, "F5"}, "f6": {vt.KeyF6, "F6"}, "f7": {vt.KeyF7, "F7"}, "f8": {vt.KeyF8, "F8"},
	"f9": {vt.KeyF9, "F9"}, "f10": {vt.KeyF10, "F10"}, "f11": {vt.KeyF11, "F11"}, "f12": {vt.KeyF12, "F12"},
}

var barMods = map[string]Mods{"ctrl": ModCtrl, "alt": ModAlt, "shift": ModShift}

// ParseBarKey reads one key bar entry: send:KEY, such as send:esc or
// send:ctrl+c, modifier:ctrl, alt or shift, or an action id.
func ParseBarKey(entry string) (BarKey, error) {
	switch {
	case strings.HasPrefix(entry, "modifier:"):
		name := strings.TrimPrefix(entry, "modifier:")
		m, ok := barMods[name]
		if !ok {
			return BarKey{}, errfmt.Errorf("%s: the modifier is not ctrl, alt or shift", entry)
		}
		return BarKey{Entry: entry, Label: name, Kind: LatchMod, Mod: m}, nil
	case strings.HasPrefix(entry, "send:"):
		k, label, err := parseKeyName(strings.TrimPrefix(entry, "send:"))
		if err != nil {
			return BarKey{}, errfmt.Errorf("%s: %w", entry, err)
		}
		return BarKey{Entry: entry, Label: label, Kind: SendKey, Key: k}, nil
	case entry == "":
		return BarKey{}, errfmt.Errorf("an empty key bar entry")
	}
	return BarKey{Entry: entry, Label: entry, Kind: RunAction, Action: entry}, nil
}

func parseKeyName(s string) (vt.KeyPressEvent, string, error) {
	var mods Mods
	label := s
	for {
		head, rest, ok := strings.Cut(s, "+")
		if !ok || rest == "" {
			break
		}
		m, known := barMods[strings.ToLower(head)]
		if !known {
			break
		}
		mods |= m
		s = rest
	}
	if n, ok := barKeyNames[strings.ToLower(s)]; ok {
		if mods == 0 {
			label = n.label
		}
		return vt.KeyPressEvent{Code: n.code, Mod: mods}, label, nil
	}
	if r, size := utf8.DecodeRuneInString(s); size == len(s) && r != utf8.RuneError {
		k := vt.KeyPressEvent{Code: r, Mod: mods}
		if mods == 0 {
			k.Text = s
		}
		return k, label, nil
	}
	return vt.KeyPressEvent{}, "", errfmt.Errorf("%q is not a key name", s)
}

// Press runs a key bar button on the pane. It returns the bytes to send for
// a key, or the action id to run for an action button. A modifier button
// latches and returns neither.
func (t *Term) Press(k BarKey) (send []byte, action string) {
	switch k.Kind {
	case LatchMod:
		t.Latch(k.Mod)
		return nil, ""
	case RunAction:
		return nil, k.Action
	}
	return t.Key(k.Key), ""
}
