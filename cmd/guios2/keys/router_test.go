package keys

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func windowRig(t *testing.T) (*ui.Tester, *Router, *[]string) {
	t.Helper()
	var ran []string
	r := New(nil, Options{Run: func(a Action) { ran = append(ran, a.Name) }})
	tt := ui.NewTester(func() {
		Card(r)
	}, 900, 600)
	tt.Frame()
	return tt, r, &ran
}

// With no pane on the stage the leader arms the router, the card shows
// after CardDelay and lists the prefix keys, and a key runs its action
// and hides the card.
func TestCardShowsAfterTheDelay(t *testing.T) {
	tt, r, ran := windowRig(t)
	title := locales.KeysEscape()
	tt.Key(ui.Ctrl, ui.KeyB)
	if !r.Armed.Peek() {
		t.Fatal("the leader did not arm the router")
	}
	if tt.HasText(title) {
		t.Fatal("the card shows before the delay")
	}
	tt.Advance(CardDelay)
	if !tt.HasText(title) {
		t.Fatalf("the card does not show after the delay: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyC)
	if len(*ran) != 1 || (*ran)[0] != r.Registry().Action(config.TablePrefixMode, "c") {
		t.Errorf("actions %q", *ran)
	}
	tt.Advance(time.Second)
	if tt.HasText(title) || r.Armed.Peek() {
		t.Error("the card stays after the action")
	}
}

// A repeating action takes its key again without the leader until the
// repeat window ends, and then the key is the pane's again.
func TestRepeatWindowEnds(t *testing.T) {
	tt, r, ran := windowRig(t)
	key := ""
	for c := rune(0x21); c < 0x7f && key == ""; c++ {
		if a := r.Registry().Action(config.TablePrefixMode, string(c)); a != "" && r.Registry().PrefixRepeats(a) {
			key = string(c)
		}
	}
	for _, k := range []string{"up", "down", "left", "right", "shift+up", "ctrl+up", "alt+up"} {
		if key != "" {
			break
		}
		if a := r.Registry().Action(config.TablePrefixMode, k); a != "" && r.Registry().PrefixRepeats(a) {
			key = k
		}
	}
	if key == "" {
		t.Skip("the default config has no repeating prefix key")
	}
	mods, k, ok := Chord(key)
	if !ok {
		t.Skipf("no key press for %q", key)
	}
	tt.Key(ui.Ctrl, ui.KeyB)
	tt.Key(mods, k)
	tt.Key(mods, k)
	if len(*ran) != 2 {
		t.Fatalf("%s ran %d times in the repeat window, want 2", key, len(*ran))
	}
	tt.Advance(RepeatWindow + 50*time.Millisecond)
	if r.Armed.Peek() {
		t.Fatal("the router still waits after the repeat window")
	}
	tt.Key(mods, k)
	if len(*ran) != 2 {
		t.Errorf("%s ran after the repeat window ended", key)
	}
}
