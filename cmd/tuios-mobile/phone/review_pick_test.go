package phone_test

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestCorrectNoteLine starts 20 points above or below a line, then saves the note after one correction.
func TestCorrectNoteLine(t *testing.T) {
	for _, d := range []device{aSmallPhone, anIPhone, aTablet} {
		for _, off := range []int{-1, 1} {
			const path = "a"
			r := openReview(t, d, 0, phonetest.Added(path, 1, 40))
			name := r.line(path, 4)
			line := r.box(name)
			if line.H != 22 {
				t.Errorf("%s: code row height %g, want 22", d.name, line.H)
			}
			at := line.Center()
			at.Y += float32(off * 20)
			r.FingerDown(at)
			r.FingerUp(at)
			r.settle()
			if r.named("Save note") || len(r.kept()) > 0 {
				t.Fatal("a tap started a note before the line was confirmed")
			}
			near := fmt.Sprintf("Added line %d: %s", 4+off, phonetest.AddedText(path, 4+off))
			if hit, ok := r.AccessByRole(ui.RoleButton, near); !ok || !hit.Selected {
				t.Fatalf("%s: tap at %v from %v missed %q in %v", d.name, at, line, near, hit.Bounds)
			}
			for _, button := range []string{"Previous line", "Next line", "Write note", "Cancel selection"} {
				b := r.box(button)
				if min(b.W, b.H) < 44 || b.X < 0 || b.X+b.W > d.w {
					t.Fatalf("%s bounds %v", button, b)
				}
			}
			if off > 0 {
				r.press("Previous line")
			} else {
				r.press("Next line")
			}
			if hit, ok := r.AccessByRole(ui.RoleButton, name); !ok || !hit.Selected || hit.Bounds.Y != line.Y {
				t.Fatalf("correction moved the text or missed the line: %v", hit)
			}
			r.press("Write note")
			r.Type("Use the same unit.")
			r.settle()
			r.press("Save note")
			if kept := r.kept(); len(kept) != 1 || kept[0].Line != 4 || kept[0].Path != path || kept[0].Quote != "text 4 of a" {
				t.Fatalf("wrong target: %+v", kept)
			}
		}
	}
}

// TestCancelNoteLine leaves no draft and cannot move to a line outside this file.
func TestCancelNoteLine(t *testing.T) {
	r := openReview(t, anIPhone, 0, phonetest.Added("a", 1, 2), phonetest.Added("b", 1, 3))
	r.SetPreferences(ui.Preferences{TextScale: 1.8, ReduceMotion: true})
	r.settle()
	r.press(r.line("a", 1))
	if prev, ok := r.AccessNamed("Previous line"); !ok || !prev.Disabled {
		t.Fatal("can go before first line")
	}
	r.press("Next line")
	if next, ok := r.AccessNamed("Next line"); !ok || !next.Disabled {
		t.Fatal("can go after last line")
	}
	r.press("Cancel selection")
	if len(r.kept()) > 0 || r.named("Write note") {
		t.Fatal("selection left a draft or an action")
	}
	r.press(r.line("a", 1))
	r.press("Next file")
	if r.named("Write note") {
		t.Fatal("selection followed into a different file")
	}
}

// TestMarkAboveNoteActions keeps the selected line visible when the actions appear.
func TestMarkAboveNoteActions(t *testing.T) {
	r := openReview(t, aSmallPhone, 0, phonetest.Added("a", 1, 40))
	var last ui.AccessInfo
	for _, el := range r.AccessAll() {
		if el.Role == ui.RoleButton && el.Bounds.H == 22 && el.Bounds.Y > last.Bounds.Y {
			last = el
		}
	}
	if last.Name == "" {
		t.Fatal("no complete code line")
	}
	at := last.Bounds.Center()
	r.FingerDown(at)
	r.FingerUp(at)
	r.settle()
	check := func(name string) {
		t.Helper()
		hit, ok := r.AccessByRole(ui.RoleButton, name)
		if !ok || !hit.Selected || hit.Bounds.H != 22 || hit.Bounds.Y+hit.Bounds.H > r.box("Write note").Y {
			t.Fatalf("cannot see the mark on %q at %v", name, hit.Bounds)
		}
	}
	check(last.Name)
	r.press("Next line")
	r.press("Previous line")
	check(last.Name)
}
