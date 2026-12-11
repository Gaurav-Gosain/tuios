package keys

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// A key the GUI table binds runs its action when the router has a handler
// for it, and goes on to the terminal when it has none.
//
// Ways it can go wrong: the key typed into the pane instead, or a GUI key
// with no handler swallowed.
func TestGUIKeyRunsItsHandler(t *testing.T) {
	r := New(nil, Options{})
	var ran []Action
	r.Handle(func(a Action) { ran = append(ran, a) }, "gui_find")
	chord := func(action string) string {
		keys := r.Registry().Keys(config.TableGUI, action)
		if len(keys) == 0 {
			t.Fatalf("no GUI key runs %s", action)
		}
		return keys[0]
	}
	mods, key, ok := Chord(config.ResolveMod(chord("gui_find")))
	if !ok {
		t.Fatalf("cannot read the find key %q", chord("gui_find"))
	}
	if !r.Key("p1", mods, key) || len(ran) != 1 || ran[0] != (Action{Name: "gui_find", Pane: "p1"}) {
		t.Errorf("the find key ran %+v", ran)
	}
	mods, key, _ = Chord(config.ResolveMod(chord("gui_toggle_sidebar")))
	if r.Key("p1", mods, key) {
		t.Error("a GUI key with no handler did not go on to the terminal")
	}
}
