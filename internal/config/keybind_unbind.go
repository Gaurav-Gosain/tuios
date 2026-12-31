package config

import (
	"slices"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Removal is one key taken off one action.
type Removal struct {
	Section string `json:"section"`
	Action  string `json:"action"`
	Key     string `json:"key"`
	// LeftUnbound is true when this was the action's last key, so the action is
	// now written as an empty list.
	LeftUnbound bool `json:"left_unbound"`
}

// UnbindKey takes one key off one action, leaving the action present with an
// empty list when it was the last one. It reports whether anything changed.
//
// The action is never deleted from the map. Deleting it would put it back to
// "not mentioned", which fillMissingKeybinds reads as a request for the
// default, and the binding would return on the next load.
func (k *KeybindingsConfig) UnbindKey(section, action, key string) (Removal, bool) {
	table := k.section(section)
	if table == nil {
		return Removal{}, false
	}
	keys, ok := table[action]
	if !ok {
		return Removal{}, false
	}
	want := lookupForm(key)
	kept := sortx.DeleteFunc(slices.Clone(keys), func(k string) bool {
		return lookupForm(k) == want
	})
	if len(kept) == len(keys) {
		return Removal{}, false
	}
	if kept == nil {
		kept = []string{}
	}
	table[action] = kept
	return Removal{
		Section:     section,
		Action:      action,
		Key:         key,
		LeftUnbound: len(kept) == 0,
	}, true
}

// UnbindAction takes every key off one action, so the action has no key at all
// and the default does not come back. It reports the keys it removed.
func (k *KeybindingsConfig) UnbindAction(section, action string) ([]Removal, bool) {
	table := k.section(section)
	if table == nil {
		return nil, false
	}
	keys, ok := table[action]
	if !ok || len(keys) == 0 {
		return nil, false
	}
	out := make([]Removal, 0, len(keys))
	for _, key := range keys {
		out = append(out, Removal{Section: section, Action: action, Key: key, LeftUnbound: true})
	}
	table[action] = []string{}
	return out, true
}

// FreeKey takes one key off every action in every section, so nothing in the
// config claims it any more. It reports what it removed, in section order.
//
// Every scope at once is the point. A key bound in window mode and in the
// prefix table is still a key the user has to press twice to be rid of, and a
// key left on one of the two scopes that reach the pane (global and
// terminal_mode) still never arrives there. Freeing one action at a time is
// what UnbindKey is for.
func (k *KeybindingsConfig) FreeKey(key string) []Removal {
	want := lookupForm(key)
	var out []Removal
	for _, name := range k.SectionNamesFor() {
		table := k.section(name)
		if table == nil {
			continue
		}
		actions := make([]string, 0, len(table))
		for action := range table {
			actions = append(actions, action)
		}
		sort.Strings(actions)
		for _, action := range actions {
			found := false
			for _, k := range table[action] {
				if lookupForm(k) == want {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			if r, ok := k.UnbindKey(name, action, key); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// StillHeldBy names every reason the key does not reach the pane's program
// after the config has stopped claiming it, or nil when nothing holds it.
//
// Commands and user actions keep their own keys. The leader is keybindings.leader_key rather than
// an entry in a section, so it is moved rather than unbound. The built-in
// terminal-mode keys are literals in the input path with no config entry at
// all. Saying so is the difference between "freed" and "the config no longer
// claims it, and it still will not arrive".
func (r *KeybindRegistry) StillHeldBy(key string) []string {
	var out []string
	for _, s := range r.TerminalModeSwallowed() {
		if lookupForm(s.Key) != lookupForm(key) {
			continue
		}
		switch s.Origin {
		case SectionAction:
			out = append(out, s.Action+" uses it. Change its key in [[actions]]")
			continue
		case SectionCommand:
			out = append(out, s.Action+" uses it. Change its key in [[keybindings.command]]")
			continue
		case "built-in":
		default:
			continue
		}
		if s.Action == "leader" {
			out = append(out, "the leader key. Set keybindings.leader_key to move it")
			continue
		}
		out = append(out, strings.ToLower(s.Desc)+", which is built in and not configurable")
	}
	return out
}

// UnboundActions returns every action a section leaves with no keys, sorted.
// These are the deliberate removals: fillMissingKeybinds never creates one.
func (k *KeybindingsConfig) UnboundActions(section string) []string {
	table := k.section(section)
	if table == nil {
		return nil
	}
	var out []string
	for action, keys := range table {
		if liveKeyCount(keys) == 0 {
			out = append(out, action)
		}
	}
	sort.Strings(out)
	return out
}

func liveKeyCount(keys []string) int {
	n := 0
	for _, key := range keys {
		if strings.TrimSpace(key) != "" {
			n++
		}
	}
	return n
}
