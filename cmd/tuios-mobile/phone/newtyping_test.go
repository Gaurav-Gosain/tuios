package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// typing puts the keyboard over the bottom of the window.
func (r *rig) typing(high float32) {
	r.t.Helper()
	r.SetInsets(24, 0, high, 0)
	r.settle()
}

// TestNewSignsInAnAgent: an agent that is not signed in can be picked. New then
// says why it cannot start and leads to the sign-in.
func TestNewSignsInAnAgent(t *testing.T) {
	var calls []caught
	r := openNew(t, aPhone, func(b *phonetest.Backend) { catch(b, "new-window", &calls) })
	r.shows("web")
	r.write(newField, "Limit the login route")
	r.tap("Gemini, Not signed in on devbox")
	if i, _ := r.AccessNamed("Start"); !i.Disabled {
		t.Errorf("Start is on: %q", r.Texts())
	}
	r.tap("Sign in")
	r.until("the terminal opens", func() bool { return len(calls) == 1 })
}

// pick touches name in a choice that shows in place of the text, and scrolls to
// it when the room is low.
func (r *rig) pick(name string) {
	r.t.Helper()
	field, _ := r.AccessNamed("Start")
	err := r.Click(name)
	for i := 0; err != nil && i < 20; i++ {
		r.Scroll(ui.Point{X: field.Bounds.X, Y: field.Bounds.Y - 30}, 0, 24)
		r.settle()
		err = r.Click(name)
	}
	if err != nil {
		row, _ := r.AccessNamed(name)
		text, _ := r.AccessNamed(newField)
		r.t.Fatalf("%v: %+v over %+v, %+v", err, row.Bounds, field.Bounds, text.Bounds)
	}
	r.settle()
}

// TestNewWithTheKeyboardUp: a person opens New, types, picks another agent and
// another folder, and starts, and the keyboard stays from the first touch to
// the last.
func TestNewWithTheKeyboardUp(t *testing.T) {
	for _, d := range []struct {
		device
		keyboard float32
	}{{aPhone, 336}, {device{name: "small", w: 360, h: 640}, 300}, {device{name: "land", w: 874, h: 402}, 200}, {aTablet, 460}} {
		for _, scale := range []float32{1, 1.3, 1.8} {
			t.Run(d.name, func(t *testing.T) {
				var calls []caught
				r := openNew(t, d.device, func(b *phonetest.Backend) { catch(b, "start-agent", &calls) })
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.shows("web")
				r.typing(d.keyboard)
				whole := func(when string) {
					t.Helper()
					if r.over(d.h-d.keyboard, newField, "Start"); !r.Focused(newField) {
						t.Fatalf("%s: the text lost the keyboard", when)
					}
					if i, _ := r.AccessNamed(newField); i.Bounds.H < 2*20*scale {
						t.Errorf("%s: the text has %.0f points", when, i.Bounds.H)
					}
				}
				whole("open")
				if i, _ := r.AccessNamed("Start"); !i.Disabled {
					t.Error("Start is on without work")
				}
				r.Type("Limit the login route")
				r.settle()
				whole("typed")
				r.tap("Agent: Claude")
				r.sees("9% left, full again on Friday")
				if !r.Focused(newField) {
					t.Fatal("the choice of the agent took the keyboard")
				}
				r.tap("Agent: Claude")
				whole("the choice is closed by its button")
				r.tap("Agent: Claude")
				if !r.back() {
					t.Fatal("Back did nothing")
				}
				whole("Back closes the choice alone")
				r.tap("Agent: Claude")
				r.pick("Codex, 9% left, full again on Friday")
				whole("another agent")
				r.tap("Folder: web on devbox")
				r.write("Find a folder or type a path", "/srv/new")
				r.pick("Use /srv/new")
				whole("another folder")
				r.tap("More")
				r.pick("Work on a copy")
				r.sees("Your files in new stay as they are")
				r.pick("Work on a copy")
				r.back()
				whole("more")
				r.tap("Agent: Codex")
				r.typing(d.bottom)
				r.hides("Agent on devbox")
				r.tap(newField)
				r.typing(d.keyboard)
				whole("the keyboard closed and came back")
				r.Type(", and test it")
				r.settle()
				r.tap("Start")
				r.until("the agent starts", func() bool { return len(calls) == 1 })
				if calls[0].params["agent"] != "codex" || calls[0].params["cwd"] != "/srv/new" {
					t.Errorf("started %+v", calls)
				}
			})
		}
	}
}
