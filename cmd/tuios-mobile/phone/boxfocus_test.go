package phone_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// writing are the pages that have a text box only after a few touches.
var writing = []screen{
	{"home ask", func(r *rig) { r.b.AnswerStarts(); r.a.SetHome("ask") }},
	{"name", func(r *rig) { r.a.AskName("New project", "Create", "", func(string) {}) }},
	{"note on a line", func(r *rig) {
		const path = "pkg/file01.go"
		r.b.AddChanges(phonetest.Added(path, 1, 40))
		to := reader()
		to.Kind = phone.RouteReview
		r.a.Open(to, false)
		r.settle()
		r.until("the changes load", func() bool { return !r.HasText("Loading") })
		r.tap("Added line 1: " + phonetest.AddedText(path, 1))
	}},
}

// mainButtons do what the page is for.
var mainButtons = []string{"Send", "Stop", "Start", "Connect", "Try again", "Add", "Add card", "Create", "Save", "Save note"}

// boxesOf names the text boxes on the screen, without the text of a file and the
// terminal.
func boxesOf(r *rig) (out []string) {
	for _, n := range r.AccessAll() {
		if n.Role == ui.RoleTextField && n.Name != "" && n.Bounds.H > 0 && !n.Offscreen && !n.ReadOnly && !strings.HasPrefix(n.Name, "Terminal") {
			out = append(out, n.Name)
		}
	}
	return out
}

// TestABoxKeepsTheFocusAndItsPlace: on each page with a text box a touch opens
// the keyboard, and the keyboard stays while it grows and while the person
// writes. The box and the main button stand over the keyboard, and over the tabs
// and the safe area when it is away.
func TestABoxKeepsTheFocusAndItsPlace(t *testing.T) {
	windows := []struct {
		device
		keyboard float32
	}{
		{device{"phone", 393, 852, 59, 0, 34, 0}, 336},
		{device{"low", 393, 480, 20, 0, 0, 0}, 216},
	}
	tested := 0
	for _, w := range windows {
		for _, scale := range []float32{1, 1.3} {
			for _, sc := range slices.Concat(screens, writing) {
				t.Run(fmt.Sprint(w.name, "/", scale, "/", sc.name), func(t *testing.T) {
					r := open(t, w.device)
					r.SetPreferences(ui.Preferences{TextScale: scale})
					r.settle()
					sc.show(r)
					r.settle()
					for _, name := range boxesOf(r) {
						r.keeps(name, w.device, w.keyboard)
						tested++
					}
					r.overTabs(w.device)
				})
			}
		}
	}
	if tested < 40 {
		t.Errorf("only %d boxes are tested", tested)
	}
}

func (r *rig) keeps(name string, d device, keyboard float32) {
	r.t.Helper()
	phonetest.Reach(r.Tester, name, func(d time.Duration) { r.Advance(d) })
	box, _ := r.AccessByRole(ui.RoleTextField, name)
	mid := ui.Point{X: box.Bounds.X + box.Bounds.W/2, Y: box.Bounds.Y + box.Bounds.H/2}
	r.FingerDown(mid)
	r.Advance(50 * time.Millisecond)
	r.FingerUp(mid)
	r.settle()
	before := r.Texts()
	stays := func(when string, text string) bool {
		n, ok := r.AccessByRole(ui.RoleTextField, name)
		on, _ := r.TextInputActive()
		if !on || !ok || !strings.Contains(n.Value, text) {
			r.t.Errorf("%q %s: keyboard %v, there %v, text %q, touched at %v, now at %v. Before: %q. Now: %q", name, when, on, ok, n.Value, mid, n.Bounds, before, r.Texts())
			return false
		}
		return true
	}
	if !stays("after a touch", "") {
		return
	}
	var mains []string
	for _, n := range r.AccessAll() {
		if n.Role == ui.RoleButton && n.Bounds.H > 0 && slices.Contains(mainButtons, n.Name) {
			mains = append(mains, n.Name)
		}
	}
	ok := true
	phone.KeyboardMoves(r.Tester, ui.Insets{Top: d.top, Bottom: d.bottom}, keyboard, func(high float32) {
		ok = ok && stays(fmt.Sprintf("with %.0f of keyboard", high), "")
	})
	if !ok {
		return
	}
	r.Type("abc")
	r.settle()
	if !stays("after three letters", "abc") {
		return
	}
	line := d.h - keyboard
	for _, what := range append([]string{name}, mains...) {
		n, there := r.AccessNamed(what)
		if what == name {
			n, there = r.AccessByRole(ui.RoleTextField, name)
		}
		if b := n.UnclippedBounds; there && (n.Bounds.H < b.H-1 && what != name || b.Y+b.H > line+0.5 && what != name || n.Bounds.H < 24 || n.Bounds.Y+n.Bounds.H > line+0.5 || n.Bounds.Y < d.top-0.5) {
			r.t.Errorf("%q: %q is from %.0f to %.0f, and shows %.0f of it. The room is from %.0f to %.0f", name, what, b.Y, b.Y+b.H, n.Bounds.H, d.top, line)
		}
	}
	phone.KeyboardMoves(r.Tester, ui.Insets{Top: d.top, Bottom: keyboard}, d.bottom, func(float32) {})
	r.pass(time.Second)
	if n, ok := r.AccessByRole(ui.RoleTextField, name); !ok || !strings.Contains(n.Value, "abc") {
		r.t.Errorf("%q lost its text: %q", name, r.Texts())
	}
}

func (r *rig) pass(d time.Duration) {
	for range int(d / (50 * time.Millisecond)) {
		r.Advance(50 * time.Millisecond)
	}
}

// overTabs scrolls to the end of the page. Nothing to touch may stay under the
// tabs or in the safe area.
func (r *rig) overTabs(d device) {
	r.t.Helper()
	for range 6 {
		r.Scroll(ui.Point{X: d.w / 2, Y: d.h / 2}, 0, 4000)
		r.Advance(200 * time.Millisecond)
	}
	end := d.h - d.bottom
	bar := []string{"Home", "Projects", "Terminal", "More", "New"}
	if tab, ok := r.AccessByRole(ui.RoleTab, "Projects"); ok && tab.Bounds.Y > d.h/2 {
		end = tab.Bounds.Y
	}
	for _, n := range r.AccessAll() {
		b := n.UnclippedBounds
		if n.Role != ui.RoleButton && n.Role != ui.RoleTextField && n.Role != ui.RoleSwitch || n.Offscreen || slices.Contains(bar, strings.TrimSpace(n.Name)) {
			continue
		}
		if mid := b.Y + b.H/2; b.H > 0 && b.Y < d.h && mid > end {
			r.t.Errorf("%q is from %.0f to %.0f, and the page ends at %.0f", n.Name, b.Y, b.Y+b.H, end)
		}
	}
}
