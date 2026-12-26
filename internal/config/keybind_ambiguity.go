package config

import (
	"slices"
	"strings"
)

// Ambiguity is a pair of key names that a terminal sends as the same byte, so
// binding one of them binds both.
//
// This is not a tuios quirk to be worked around. It is what a VT100 keyboard
// was: Ctrl+letter is the letter's code with the top three bits cleared, and
// Tab, Return and Escape happen to sit exactly where Ctrl+I, Ctrl+M and Ctrl+[
// land. Nothing downstream of the terminal can undo that, which is why the only
// thing that changes the answer is the terminal agreeing to send something else.
type Ambiguity struct {
	// Keys are the names that collapse onto one another.
	Keys []string `json:"keys"`
	// Byte is the control code they all arrive as in the legacy encoding.
	Byte byte `json:"byte"`
	// Why is the one sentence explaining the pair.
	Why string `json:"why"`
	// Separable is whether the Kitty keyboard protocol's disambiguation can
	// tell them apart when the host grants it. All the control-code pairs can
	// be; the pair kept here that cannot is noted in its Why.
	Separable bool `json:"separable"`
}

// AmbiguityFor returns the pair a key belongs to, and whether it is in one.
func AmbiguityFor(key string) (Ambiguity, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	for _, a := range Ambiguities() {
		if slices.Contains(a.Keys, key) {
			return a, true
		}
	}
	return Ambiguity{}, false
}

// AmbiguitySurprises reports whether key is the spelling of its pair that
// catches people out.
//
// Both halves of a pair are equally ambiguous, but only one of them is worth
// warning about unprompted. Someone who binds Esc knows they bound Esc; being
// told it is also Ctrl+[ is noise, and with Esc, Tab and Enter bound in nine
// scopes it is fourteen rows of noise in the default config. Someone who binds
// Ctrl+I and finds Tab stops working has hit the actual bug.
//
// The recorder still answers in both directions, because there the user pressed
// the key and is asking.
func AmbiguitySurprises(key string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(key)), "ctrl+")
}

// AmbiguityPartners returns the other names in key's pair, excluding key
// itself, or nil when it is in no pair.
func AmbiguityPartners(key string) []string {
	a, ok := AmbiguityFor(key)
	if !ok {
		return nil
	}
	key = strings.ToLower(strings.TrimSpace(key))
	var out []string
	for _, k := range a.Keys {
		if k != key {
			out = append(out, k)
		}
	}
	return out
}

// AmbiguityVerdict is what to tell a user about a key they just pressed, given
// whether the host terminal agreed to disambiguate.
//
// The host's answer is the whole of it. tuios asks for disambiguation on every
// view; a terminal that granted it sends Ctrl+I as an escape sequence carrying
// the modifier, and the pair genuinely separates. A terminal that did not sends
// 0x09 and there is nothing to separate.
func AmbiguityVerdict(key string, hostDisambiguates bool) string {
	a, ok := AmbiguityFor(key)
	if !ok {
		return ""
	}
	partners := strings.Join(AmbiguityPartners(key), " and ")
	if !a.Separable {
		return a.Why + " This host cannot separate them, so " + key + " and " + partners + " are the same binding."
	}
	if hostDisambiguates {
		return a.Why + " This terminal reports disambiguated keys, so " + key + " and " + partners + " are separate here. On a terminal that does not, they are one key."
	}
	return a.Why + " This terminal does not separate these keys, so binding " + key + " also binds " + partners + "."
}
