package phone

import (
	"slices"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestKeyOrder: the person moves a key with the arrows or with a held finger.
// The order is saved, and Reset gives the first order back.
func TestKeyOrder(t *testing.T) {
	var saved []string
	a := New(&artBackend{}, Hooks{SaveSettings: func(s Settings) { saved = s.KeyOrder }}, Settings{})
	tt := ui.NewTesterWith(func() { column(s.Grow(1)).Children(a.keyOrder) }, 393, 1200, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	click := func(name string) {
		t.Helper()
		press(t, tt, name)
		tt.Advance(time.Second)
	}
	order := func() []string {
		var names []string
		for _, k := range a.barOrder() {
			names = append(names, barLabel(k))
		}
		return names
	}
	want := func(when string, names ...string) {
		t.Helper()
		if got := order()[:len(names)]; !slices.Equal(got, names) {
			t.Fatalf("after %s the order is %q", when, got)
		}
	}
	first := []string{"Esc", "Tab", "Ctrl", "Left", "Up", "Down", "Right", "Alt", "^C", "Home", "End", "PgUp", "PgDn", "Inbox"}
	click("Key order")
	want("nothing", first...)
	if tt.HasText("Reset the order") {
		t.Error("Reset shows before a change")
	}
	click("Move Ctrl up")
	want("the arrow", "Esc", "Ctrl", "Tab", "Left")
	click("Move Esc down")
	want("the second arrow", "Ctrl", "Esc", "Tab", "Left")
	from, ok := tt.AccessNamed("Move Tab up")
	to, ok2 := tt.AccessNamed("Move Ctrl up")
	if !ok || !ok2 {
		t.Fatal(tt.Texts())
	}
	x, y := float32(60), from.Bounds.Y+from.Bounds.H/2
	f := finger{tt, 1}
	f.down(x, y)
	tt.Advance(800 * time.Millisecond)
	end := to.Bounds.Y + 4
	for i := range 11 {
		f.move(x, y+(end-y)*float32(i)/10)
		tt.Advance(20 * time.Millisecond)
	}
	f.up(x, end)
	tt.Advance(time.Second)
	want("the drag", "Tab", "Ctrl", "Esc", "Left")
	if len(saved) != len(first) || !slices.Equal(saved, a.Settings().KeyOrder) {
		t.Errorf("saved %q", saved)
	}
	click("Reset the order")
	want("the reset", first...)
	if saved != nil {
		t.Errorf("saved %q after the reset", saved)
	}
}
