package settings

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// ConfigKeyOf converts a legacy accelerator to a tuios key.
func ConfigKeyOf(accel string) string {
	parts := strings.Split(accel, "+")
	if strings.HasSuffix(accel, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	for i, p := range parts {
		switch strings.ToLower(p) {
		case "cmdorctrl", "commandorcontrol":
			parts[i] = config.ModToken
		case "command", "super", "meta", "win":
			parts[i] = "cmd"
		case "control":
			parts[i] = "ctrl"
		case "option":
			parts[i] = "alt"
		case "pageup":
			parts[i] = "pgup"
		case "pagedown":
			parts[i] = "pgdown"
		case "escape":
			parts[i] = "esc"
		default:
			parts[i] = strings.ToLower(p)
		}
	}
	return strings.Join(parts, "+")
}

// MigrateShortcuts transfers legacy menu shortcuts to the shared keybindings.
func MigrateShortcuts(s *Settings) error {
	if len(s.Shortcuts) == 0 {
		return nil
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return err
	}
	gui := cfg.Keybindings.GUI
	remaining := make(map[string]string)
	for id := range s.Shortcuts {
		if keys, ok := strings.CutPrefix(id, UnbindShortcut); ok {
			key := config.ResolveMod(ConfigKeyOf(keys))
			for action, have := range gui {
				gui[action] = slices.DeleteFunc(slices.Clone(have), func(k string) bool {
					return config.SameKey(config.ResolveMod(k), key)
				})
			}
		}
	}
	for id, accel := range s.Shortcuts {
		if strings.HasPrefix(id, UnbindShortcut) {
			continue
		}
		action, ok := config.GUIMenuIDs()[id]
		if !ok {
			remaining[id] = accel
			continue
		}
		gui[action] = []string{}
		if accel != "" {
			gui[action] = []string{ConfigKeyOf(accel)}
		}
	}
	if len(remaining) == len(s.Shortcuts) {
		return nil
	}
	if _, err := config.SaveUserConfig(cfg); err != nil {
		return err
	}
	next := *s
	next.Shortcuts = remaining
	if err := Save(next); err != nil {
		return err
	}
	*s = next
	return nil
}
