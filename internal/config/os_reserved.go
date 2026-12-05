package config

import (
	"os"
	"slices"
	"strings"
)

// ReservedKey is a key the operating system or the desktop takes before any
// app sees it. A binding on it loads but never runs.
type ReservedKey struct {
	// Key is the key in config.toml spelling. A base of "*" stands for every
	// key with these modifiers: "super+*" is every Super chord.
	Key string `json:"key"`
	// Reason says what the system does with the key.
	Reason string `json:"reason"`
	// Owner is the action that may use the key, because the app gives the
	// key to that action itself: cmd+q quits on macOS.
	Owner string `json:"owner,omitempty"`
}

// The platform names osReserved knows. PlatformGNOME is Linux with the GNOME
// desktop, read from XDG_CURRENT_DESKTOP.
const (
	PlatformDarwin  = "darwin"
	PlatformWindows = "windows"
	PlatformGNOME   = "gnome"
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
)

var osReserved = map[string][]ReservedKey{
	PlatformDarwin: {
		{Key: "cmd+q", Reason: "macOS quits the app with Cmd+Q.", Owner: "gui_quit"},
		{Key: "cmd+h", Reason: "macOS hides the app with Cmd+H."},
		{Key: "cmd+tab", Reason: "macOS switches apps with Cmd+Tab."},
		{Key: "cmd+shift+tab", Reason: "macOS switches apps with Cmd+Shift+Tab."},
		{Key: "cmd+space", Reason: "macOS opens Spotlight with Cmd+Space."},
		{Key: "cmd+`", Reason: "macOS moves between the windows of the app with Cmd+`."},
		{Key: "cmd+alt+esc", Reason: "macOS opens Force Quit with Cmd+Option+Esc."},
		{Key: "cmd+shift+3", Reason: "macOS takes a screenshot with Cmd+Shift+3."},
		{Key: "cmd+shift+4", Reason: "macOS takes a screenshot with Cmd+Shift+4."},
		{Key: "cmd+shift+5", Reason: "macOS opens the screenshot tool with Cmd+Shift+5."},
		{Key: "ctrl+left", Reason: "macOS moves to the Space on the left with Ctrl+Left. You can turn this off in System Settings."},
		{Key: "ctrl+right", Reason: "macOS moves to the Space on the right with Ctrl+Right. You can turn this off in System Settings."},
		{Key: "ctrl+up", Reason: "macOS opens Mission Control with Ctrl+Up. You can turn this off in System Settings."},
		{Key: "ctrl+down", Reason: "macOS shows the windows of the app with Ctrl+Down. You can turn this off in System Settings."},
	},
	PlatformWindows: {
		{Key: "super+*", Reason: "Windows keeps the keys with the Windows key."},
		{Key: "alt+tab", Reason: "Windows switches apps with Alt+Tab."},
		{Key: "alt+f4", Reason: "Windows closes the window with Alt+F4."},
		{Key: "ctrl+alt+delete", Reason: "Windows opens the security screen with Ctrl+Alt+Delete."},
	},
	PlatformGNOME: {
		{Key: "super+*", Reason: "GNOME keeps the keys with the Super key."},
		{Key: "alt+tab", Reason: "GNOME switches apps with Alt+Tab."},
		{Key: "alt+f4", Reason: "GNOME closes the window with Alt+F4."},
	},
	PlatformIOS: {
		{Key: "cmd+h", Reason: "iOS goes to the Home Screen with Cmd+H."},
		{Key: "cmd+space", Reason: "iOS opens search with Cmd+Space."},
		{Key: "cmd+tab", Reason: "iOS switches apps with Cmd+Tab."},
	},
	PlatformAndroid: {
		{Key: "super+*", Reason: "Android keeps the keys with the Meta key."},
	},
}

// ReservedPlatforms names the platforms whose reserved keys apply on this
// host: darwin on macOS, windows on Windows, and gnome on a Linux desktop
// that XDG_CURRENT_DESKTOP names as GNOME.
func ReservedPlatforms() []string {
	switch p := HostPlatform(); p {
	case PlatformDarwin, PlatformWindows, PlatformIOS, PlatformAndroid:
		return []string{p}
	}
	if strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), PlatformGNOME) {
		return []string{PlatformGNOME}
	}
	return nil
}

// ReservedFor returns the entry that reserves key on platform, and whether
// there is one. action is the action the key is bound to: the entry does not
// count for its Owner.
func ReservedFor(platform, key, action string) (ReservedKey, bool) {
	mods, base, ok := splitKeyChord(strings.ToLower(CanonicalKey(key)))
	if !ok {
		return ReservedKey{}, false
	}
	for _, r := range osReserved[platform] {
		rmods, rbase, _ := splitKeyChord(CanonicalKey(r.Key))
		if rbase == "*" {
			if len(mods) > 0 && containsAll(mods, rmods) {
				return reservedOrOwned(r, action)
			}
			continue
		}
		if rbase == base && slices.Equal(rmods, mods) {
			return reservedOrOwned(r, action)
		}
	}
	return ReservedKey{}, false
}

func reservedOrOwned(r ReservedKey, action string) (ReservedKey, bool) {
	if r.Owner != "" && r.Owner == action {
		return ReservedKey{}, false
	}
	return r, true
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// ReservedBinding is a binding on a key the system takes first.
type ReservedBinding struct {
	Scope    string `json:"scope"`
	Section  string `json:"section"`
	Action   string `json:"action"`
	Key      string `json:"key"`
	Press    string `json:"press"`
	Platform string `json:"platform"`
	Reason   string `json:"reason"`
}

// Reserved returns every live binding whose key the system takes before
// tuios sees it, on the platforms ReservedPlatforms names. The first key of a
// chord is the one checked: a prefix key after the leader reaches tuios.
func (r *KeybindRegistry) Reserved() []ReservedBinding {
	platforms := ReservedPlatforms()
	if len(platforms) == 0 {
		return nil
	}
	var out []ReservedBinding
	leader := r.config.Keybindings.LeaderKey
	if leader == "" {
		leader = DefaultLeaderKey
	}
	for _, p := range platforms {
		if res, ok := ReservedFor(p, leader, LeaderAction); ok {
			out = append(out, ReservedBinding{Section: "keybindings", Action: "leader_key",
				Key: leader, Press: ResolveMod(leader), Platform: p, Reason: res.Reason})
			break
		}
	}
	for _, b := range r.Bindings() {
		if b.Unbound || b.Shadowed || strings.Contains(b.Press, " ") {
			continue
		}
		for _, p := range platforms {
			if res, ok := ReservedFor(p, b.Key, b.Action); ok {
				out = append(out, ReservedBinding{Scope: b.Scope, Section: b.Section, Action: b.Action,
					Key: b.Key, Press: b.Press, Platform: p, Reason: res.Reason})
				break
			}
		}
	}
	return out
}

// GUISteal is a key in [keybindings.gui] that the program in the pane loses:
// Ctrl and a letter, off macOS.
type GUISteal struct {
	Action string `json:"action"`
	Key    string `json:"key"`
	Press  string `json:"press"`
}

// GUISteals returns every live [keybindings.gui] binding on Ctrl and a
// letter, off macOS. The GUI app runs such a key and the program in the pane
// never gets it. On macOS the Cmd chords are free, so this is empty there.
func (r *KeybindRegistry) GUISteals() []GUISteal {
	if macOSHost {
		return nil
	}
	var out []GUISteal
	for _, b := range r.Bindings() {
		if b.Scope != ScopeGUI || b.Unbound || b.Shadowed {
			continue
		}
		mods, base, ok := splitKeyChord(strings.ToLower(CanonicalKey(b.Key)))
		if !ok || !slices.Equal(mods, []string{ModCtrl}) || len(base) != 1 || base[0] < 'a' || base[0] > 'z' {
			continue
		}
		out = append(out, GUISteal{Action: b.Action, Key: b.Key, Press: b.Press})
	}
	return out
}
