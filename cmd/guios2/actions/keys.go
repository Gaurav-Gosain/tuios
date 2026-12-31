package actions

import (
	"runtime"
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// Keys returns the key hints of an entry from the config: the window
// shortcut ([keybindings.gui]) and the leader sequence, as the palette
// draws them. Either may be "".
func Keys(reg *config.KeybindRegistry, cfg *config.UserConfig, e Entry) (window, leader string) {
	return KeysFor(reg, cfg, e, runtime.GOOS)
}

// KeysFor formats the key hints of e for targetOS ("darwin", "linux", etc.).
func KeysFor(reg *config.KeybindRegistry, cfg *config.UserConfig, e Entry, targetOS string) (window, leader string) {
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	if cfg == nil {
		return "", ""
	}
	names := e.Names()
	for _, name := range names {
		for _, k := range cfg.Keybindings.GUI[name] {
			if window == "" {
				window = ChordFor(k, targetOS)
			}
		}
	}
	if reg == nil {
		return window, ""
	}
	lead := cfg.Keybindings.LeaderKey
	if lead == "" {
		lead = "ctrl+b"
	}
	presses := config.PressesByAction(reg)
	for _, name := range names {
		for _, p := range presses[name] {
			if rest, ok := strings.CutPrefix(p, lead+" "); ok {
				parts := []string{ChordFor(lead, targetOS)}
				for k := range strings.FieldsSeq(rest) {
					parts = append(parts, ChordFor(k, targetOS))
				}
				return window, strings.Join(parts, " ")
			}
		}
	}
	return window, ""
}

var keyNames = map[string][2]string{
	"enter": {"↵", "Enter"}, "return": {"↵", "Enter"}, "tab": {"⇥", "Tab"}, "space": {"Space", "Space"},
	"backspace": {"⌫", "Backspace"}, "delete": {"⌦", "Del"}, "esc": {"⎋", "Esc"}, "escape": {"⎋", "Esc"},
	"up": {"↑", "↑"}, "down": {"↓", "↓"}, "left": {"←", "←"}, "right": {"→", "→"},
	"home": {"⇱", "Home"}, "end": {"⇲", "End"}, "pgup": {"⇞", "PgUp"}, "pgdown": {"⇟", "PgDn"},
	"pageup": {"⇞", "PgUp"}, "pagedown": {"⇟", "PgDn"}, "plus": {"+", "+"},
}

// Accelerator returns a key of the config as an accelerator that
// ui.ParseKeyShortcut reads, as "Ctrl+Shift+P", "" when it has none.
func Accelerator(key string) string {
	canon := config.CanonicalKey(config.ResolveMod(key))
	if canon == "" {
		return ""
	}
	parts := strings.Split(canon, "+")
	if strings.HasSuffix(canon, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	out := make([]string, 0, len(parts))
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case config.ModCtrl:
			out = append(out, "Ctrl")
		case config.ModAlt:
			out = append(out, "Alt")
		case config.ModShift:
			out = append(out, "Shift")
		case config.ModSuper:
			out = append(out, "Super")
		default:
			return ""
		}
	}
	base := parts[len(parts)-1]
	if n, ok := keyNames[base]; ok && len(n[1]) > 1 {
		base = n[1]
	}
	return strings.Join(append(out, strings.ToUpper(base[:1])+base[1:]), "+")
}

func resolveModFor(key, targetOS string) string {
	parts := strings.Split(key, "+")
	if len(parts) < 2 {
		return key
	}
	mod := "ctrl"
	if targetOS == "darwin" {
		mod = "cmd"
	}
	changed := false
	for i, p := range parts[:len(parts)-1] {
		if strings.EqualFold(strings.TrimSpace(p), config.ModToken) {
			parts[i] = mod
			changed = true
		}
	}
	if !changed {
		return key
	}
	return strings.Join(parts, "+")
}

// Chord returns a key of the config, as "ctrl+shift+t" or "mod+k", as the
// platform writes it: "⌃⇧T" on a Mac, "Ctrl+Shift+T" elsewhere.
func Chord(key string) string {
	return ChordFor(key, runtime.GOOS)
}

// ChordFor formats a key of the config for targetOS ("darwin" uses Mac glyphs).
func ChordFor(key, targetOS string) string {
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	if r := []rune(key); len(r) == 1 && unicode.IsLetter(r[0]) {
		return key
	}
	canon := config.CanonicalKey(resolveModFor(key, targetOS))
	if canon == "" {
		return ""
	}
	parts := strings.Split(canon, "+")
	if strings.HasSuffix(canon, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	base := parts[len(parts)-1]
	mac := targetOS == "darwin"
	name := strings.ToUpper(base)
	if n, ok := keyNames[base]; ok {
		name = n[1]
		if mac {
			name = n[0]
		}
	}
	var ctrl, alt, shift, super bool
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case config.ModCtrl:
			ctrl = true
		case config.ModAlt:
			alt = true
		case config.ModShift:
			shift = true
		case config.ModSuper:
			super = true
		}
	}
	if mac {
		var b strings.Builder
		for _, m := range []struct {
			on bool
			g  string
		}{{ctrl, "⌃"}, {alt, "⌥"}, {shift, "⇧"}, {super, "⌘"}} {
			if m.on {
				b.WriteString(m.g)
			}
		}
		return b.String() + name
	}
	var out []string
	for _, m := range []struct {
		on bool
		w  string
	}{{super, "Super"}, {ctrl, "Ctrl"}, {alt, "Alt"}, {shift, "Shift"}} {
		if m.on {
			out = append(out, m.w)
		}
	}
	return strings.Join(append(out, name), "+")
}
