//go:build mygo0

package phone

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func orderRig(t *testing.T) (*emptyRig, *[]string) {
	t.Helper()
	r := emptySession(t, 393, 1400, nil)
	saved := new([]string)
	r.a.Hooks.SaveSettings = func(s Settings) { *saved = s.KeyOrder }
	r.a.SetTab(TabSettings)
	r.pass(time.Second)
	if err := r.tt.Click("Key order"); err != nil {
		t.Fatal(err)
	}
	r.pass(time.Second)
	return r, saved
}

func (r *emptyRig) order() []string {
	var names []string
	for _, k := range r.a.barOrder() {
		names = append(names, barLabel(k))
	}
	return names
}

// TestKeyOrder: the person moves a key with the arrows or by a held finger.
// The bar follows, the order is saved, and Reset gives the first order back.
func TestKeyOrder(t *testing.T) {
	r, saved := orderRig(t)
	first := []string{"esc", "tab", "ctrl", "alt", "^C", "home", "end", "pgup", "pgdn", "Inbox"}
	if got := r.order(); !slices.Equal(got, first) {
		t.Fatalf("the first order is %q", got)
	}
	if r.shows("Reset the order") {
		t.Error("Reset shows before a change")
	}
	if err := r.tt.Click("Move ctrl up"); err != nil {
		t.Fatal(err)
	}
	r.pass(time.Second)
	if got := r.order()[:4]; !slices.Equal(got, []string{"esc", "ctrl", "tab", "alt"}) {
		t.Fatalf("after the arrow the order is %q", got)
	}
	if err := r.tt.Click("Move esc down"); err != nil {
		t.Fatal(err)
	}
	r.pass(time.Second)
	if got := r.order()[:4]; !slices.Equal(got, []string{"ctrl", "esc", "tab", "alt"}) {
		t.Fatalf("after the second arrow the order is %q", got)
	}
	from, _ := r.tt.Find("tab")
	to, _ := r.tt.Find("ctrl")
	x, y := from.X+from.W/2, from.Y+from.H/2
	r.tt.FingerDown(x, y)
	for range 8 {
		r.pass(100 * time.Millisecond)
	}
	for i := range 11 {
		r.tt.FingerMove(x, y+(to.Y+10-y)*float32(i)/10)
		r.pass(20 * time.Millisecond)
	}
	r.tt.FingerUp(x, to.Y+10)
	r.pass(time.Second)
	if got := r.order()[:4]; !slices.Equal(got, []string{"tab", "ctrl", "esc", "alt"}) {
		t.Fatalf("after the drag the order is %q", got)
	}
	if !slices.Equal(*saved, r.a.Set.KeyOrder) || len(*saved) != len(first) {
		t.Errorf("saved %q", *saved)
	}
	if err := r.tt.Click("Reset the order"); err != nil {
		t.Fatal(err)
	}
	r.pass(time.Second)
	if got := r.order(); !slices.Equal(got, first) || *saved != nil {
		t.Errorf("after the reset the order is %q, saved %q", got, *saved)
	}
}

// TestKeyOrderInTheBar: the bar draws the keys in the saved order. A key that
// the saved order does not name goes last, and an unknown name does nothing.
func TestKeyOrderInTheBar(t *testing.T) {
	r := emptySession(t, 1280, 800, []string{"open", "write"})
	var set Settings
	if err := json.Unmarshal([]byte(`{"KeyOrder":["send:ctrl+c","gone","send:tab"]}`), &set); err != nil {
		t.Fatal(err)
	}
	r.a.Set.KeyOrder = set.KeyOrder
	r.a.openPane("devbox", "web", "w1", "shell", "")
	r.a.Set.KeyBar = KeyBarAlways
	r.pass(time.Second)
	last := float32(0)
	for _, k := range []string{"^C", "tab", "esc", "ctrl", "alt"} {
		at, ok := r.tt.Find(k)
		if !ok || at.X <= last {
			t.Fatalf("%s is at %v after %v, shown %v", k, at.X, last, ok)
		}
		last = at.X
	}
}
