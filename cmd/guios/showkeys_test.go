package main

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func castKeys(a *App) []string {
	var out []string
	for _, k := range a.cast.keys {
		out = append(out, k.key)
	}
	return out
}

// On Linux the input method takes the press of a key that types text, so
// guios sees only its InputText. The letters must show all the same.
func TestKeycastShowsTextTheInputMethodTook(t *testing.T) {
	on := true
	a := &App{}
	a.cast.on = &on
	a.seeInput(ui.InputEvent{Kind: ui.InputText, Text: "hi"})
	a.seeInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace})
	a.seeInput(ui.InputEvent{Kind: ui.InputText, Text: " "})
	if got, want := castKeys(a), []string{"H", "I", "Backspace", "Space"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
}

// Where the key down comes first, as on macOS, its text must not show twice.
func TestKeycastShowsAKeyAndItsTextOnce(t *testing.T) {
	on := true
	a := &App{}
	a.cast.on = &on
	a.seeInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyA})
	a.seeInput(ui.InputEvent{Kind: ui.InputText, Text: "a"})
	a.seeInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyB})
	a.seeInput(ui.InputEvent{Kind: ui.InputText, Text: "b"})
	if got, want := castKeys(a), []string{"A", "B"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
}
