package keys

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func normKey(k string) string {
	k = strings.TrimSpace(k)
	if utf8.RuneCountInString(k) == 1 {
		return k
	}
	return strings.ToLower(k)
}

func keyBytes(k string) []byte {
	switch {
	case strings.HasPrefix(k, "ctrl+"):
		rest := strings.TrimPrefix(k, "ctrl+")
		switch rest {
		case "space", "@", "2":
			return []byte{0}
		case "[":
			return []byte{0x1b}
		case "\\":
			return []byte{0x1c}
		case "]":
			return []byte{0x1d}
		}
		if len(rest) == 1 && rest[0] >= 'a' && rest[0] <= 'z' {
			return []byte{rest[0] & 0x1f}
		}
	case strings.HasPrefix(k, "alt+"):
		if b := keyBytes(strings.TrimPrefix(k, "alt+")); b != nil {
			return append([]byte{0x1b}, b...)
		}
	case utf8.RuneCountInString(k) == 1:
		return []byte(k)
	}
	return nil
}

var keyNames = map[ui.Key]string{
	ui.KeyEnter: "enter", ui.KeyEscape: "esc", ui.KeyBackspace: "backspace", ui.KeyTab: "tab",
	ui.KeySpace: "space", ui.KeyDelete: "delete", ui.KeyInsert: "insert", ui.KeyHome: "home",
	ui.KeyEnd: "end", ui.KeyPageUp: "pgup", ui.KeyPageDown: "pgdown", ui.KeyLeft: "left",
	ui.KeyRight: "right", ui.KeyUp: "up", ui.KeyDown: "down",
}

var usChars = map[ui.Key][2]string{
	ui.KeyMinus: {"-", "_"}, ui.KeyEqual: {"=", "+"}, ui.KeyComma: {",", "<"}, ui.KeyPeriod: {".", ">"},
	ui.KeySlash: {"/", "?"}, ui.KeySemicolon: {";", ":"}, ui.KeyQuote: {"'", "\""},
	ui.KeyBracketLeft: {"[", "{"}, ui.KeyBracketRight: {"]", "}"}, ui.KeyBackslash: {"\\", "|"},
	ui.KeyBackquote: {"`", "~"}, ui.Key0: {"0", ")"}, ui.Key1: {"1", "!"}, ui.Key2: {"2", "@"},
	ui.Key3: {"3", "#"}, ui.Key4: {"4", "$"}, ui.Key5: {"5", "%"}, ui.Key6: {"6", "^"},
	ui.Key7: {"7", "&"}, ui.Key8: {"8", "*"}, ui.Key9: {"9", "("},
}

// KeyString returns a key press in the config's words, as "ctrl+b" or
// "%", and whether it has a name there.
func KeyString(mods ui.Modifiers, key ui.Key) (string, bool) {
	var base string
	shift := mods&ui.Shift != 0
	chord := mods&(ui.Ctrl|ui.Alt|ui.Super) != 0
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		base = string(rune('a' + int(key-ui.KeyA)))
		if shift && !chord {
			return strings.ToUpper(base), true
		}
	case usChars[key] != [2]string{}:
		c := usChars[key]
		if shift && !chord {
			return c[1], true
		}
		base = c[0]
	case keyNames[key] != "":
		base = keyNames[key]
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		base = "f" + strconv.Itoa(int(key-ui.KeyF1)+1)
	default:
		return "", false
	}
	var b strings.Builder
	if mods&ui.Ctrl != 0 {
		b.WriteString("ctrl+")
	}
	if mods&ui.Alt != 0 {
		b.WriteString("alt+")
	}
	if shift {
		b.WriteString("shift+")
	}
	if mods&ui.Super != 0 {
		b.WriteString("super+")
	}
	b.WriteString(base)
	return b.String(), true
}

// Input returns the bytes a terminal program gets for a key press, or nil
// for one with Super or with no bytes. A key that types text gives the
// bytes of its chord, as Ctrl+C gives 0x03.
func Input(mods ui.Modifiers, key ui.Key) []byte {
	if mods&ui.Super != 0 {
		return nil
	}
	if mods == 0 {
		return []byte(plainInput[key])
	}
	if mods == ui.Shift && key == ui.KeyTab {
		return []byte("\x1b[Z")
	}
	if k, ok := KeyString(mods, key); ok {
		return keyBytes(k)
	}
	return nil
}

var plainInput = map[ui.Key]string{
	ui.KeyEnter: "\r", ui.KeyTab: "\t", ui.KeyBackspace: "\x7f", ui.KeyEscape: "\x1b",
	ui.KeyUp: "\x1b[A", ui.KeyDown: "\x1b[B", ui.KeyRight: "\x1b[C", ui.KeyLeft: "\x1b[D",
	ui.KeyHome: "\x1b[H", ui.KeyEnd: "\x1b[F", ui.KeyDelete: "\x1b[3~", ui.KeyInsert: "\x1b[2~",
	ui.KeyPageUp: "\x1b[5~", ui.KeyPageDown: "\x1b[6~",
}

// TypesText reports whether a key press types text: a letter, a sign or
// space, with no modifier but Shift.
func TypesText(mods ui.Modifiers, key ui.Key) bool {
	if mods&^ui.Shift != 0 {
		return false
	}
	return key >= ui.KeyA && key <= ui.KeyZ || usChars[key] != [2]string{} || key == ui.KeySpace
}

func typedKey(text string) (string, bool) {
	r, n := utf8.DecodeRuneInString(text)
	if n != len(text) || r == utf8.RuneError {
		return "", false
	}
	switch {
	case r == ' ':
		return "space", true
	case r < 0x20 || r == 0x7f:
		return "", false
	}
	return string(r), true
}

// Chord returns the key press a key in the config's words names, as the
// leader for a shortcut of the window.
func Chord(k string) (ui.Modifiers, ui.Key, bool) {
	parts := strings.Split(k, "+")
	var mods ui.Modifiers
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			mods |= ui.Ctrl
		case "alt", "opt":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		case "super", "cmd":
			mods |= ui.Super
		}
	}
	last := parts[len(parts)-1]
	if len(last) == 1 && last[0] >= 'A' && last[0] <= 'Z' {
		return mods | ui.Shift, ui.KeyA + ui.Key(last[0]-'A'), true
	}
	for key, c := range usChars {
		if c[1] == last {
			return mods | ui.Shift, key, true
		}
	}
	for key := ui.KeyA; key <= ui.KeyZ; key++ {
		if s, _ := KeyString(0, key); s == last {
			return mods, key, true
		}
	}
	for key, name := range keyNames {
		if name == last {
			return mods, key, true
		}
	}
	for key, c := range usChars {
		if c[0] == last {
			return mods, key, true
		}
	}
	return 0, 0, false
}

// Label returns a key in the config's words as the key caps show it.
func Label(k string) string {
	l := config.KeyLabel(k)
	if i := strings.LastIndexByte(l, '+'); i > 0 && i == len(l)-2 {
		l = l[:i+1] + strings.ToUpper(l[i+1:])
	}
	return l
}
