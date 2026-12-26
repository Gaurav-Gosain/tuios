package config

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// TestMobileChordsFollowGUIKeys checks the hardware keyboard chords of
// tuios-mobile against the Linux keys of [keybindings.gui]: an action that
// has a guios key has the same chord on the phone, and every action id is
// one the registry or the GUI knows.
func TestMobileChordsFollowGUIKeys(t *testing.T) {
	defer ForceMacOSHost(false)()
	gui := getDefaultGUIKeybinds()
	for id, chords := range appui.DefaultChords {
		_, inRegistry := ActionDescriptions()[id]
		_, inGUI := GUIActionDescriptions()[id]
		_, phoneOnly := appui.ChordDescriptions[id]
		if !inRegistry && !inGUI && !phoneOnly {
			t.Errorf("%s: no action has this id", id)
		}
		keys, ok := gui[id]
		if !ok {
			continue
		}
		for _, k := range keys {
			if !slices.Contains(chords, appui.NormalizeChord(k)) {
				t.Errorf("%s: guios has %q, the phone has %v", id, k, chords)
			}
		}
	}
}
