package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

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
				r.shows("62% left. Full again at 18:00.")
				r.typing(d.keyboard)
				start := "Start"
				whole := func(when string) {
					t.Helper()
					if r.over(d.h-d.keyboard, newField, start); !r.Focused(newField) {
						t.Fatalf("%s: the text lost the keyboard", when)
					}
					if i, _ := r.AccessNamed(newField); i.Bounds.H < 2*20*scale {
						t.Errorf("%s: the text has %.0f points", when, i.Bounds.H)
					}
				}
				whole("open")
				if !r.named("Close") {
					t.Error("New has no Close")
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
				r.write("Find a folder or a path", "/srv/new")
				r.pick("Use /srv/new")
				whole("another folder")
				if r.named("More") {
					r.tap("More")
					r.pick("Work on a copy")
					r.sees("Your files in new stay as they are")
					r.pick("Work on a copy")
					r.back()
					whole("more")
				} else if d.name != "small" || scale < 1.8 {
					t.Error("New has no More")
				}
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

// TestNewOpensAnAgentWithoutWork: with an empty box New opens the agent alone,
// and gives it no message.
func TestNewOpensAnAgentWithoutWork(t *testing.T) {
	for _, keyboard := range []float32{0, 336} {
		var calls []caught
		r := openNew(t, aPhone, func(b *phonetest.Backend) { catch(b, "start-agent", &calls) })
		r.shows("62% left. Full again at 18:00.")
		if keyboard > 0 {
			r.typing(keyboard)
		}
		r.tap("Start")
		r.until("the agent opens", func() bool { return len(calls) == 1 })
		r.settle()
		if calls[0].params["cwd"] != "/home/me/src/web" || r.queued() > 0 || r.HasText("Giving it your message") || r.HasText("Gave it your message") {
			t.Errorf("opened %+v with %d messages: %q", calls, r.queued(), r.Texts())
		}
	}
}

// TestNewShowsWholeLines: over the keyboard the text box is as high as its whole
// lines, and the line with the caret shows.
func TestNewShowsWholeLines(t *testing.T) {
	for _, d := range []struct {
		device
		keyboard float32
	}{{aPhone, 336}, {device{name: "small", w: 360, h: 640}, 320}, {device{name: "land", w: 874, h: 402}, 200}} {
		for _, scale := range []float32{1, 1.3, 1.8} {
			t.Run(d.name, func(t *testing.T) {
				r := openNew(t, d.device)
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.shows("web")
				r.Type("Find out why the uploads run twice. Add a test for a lost reply, then fix it. Then look at the other callers of the queue, and write down what each of them does when the reply is late. End here")
				r.settle()
				r.typing(d.keyboard)
				in, _ := r.AccessNamed(newField)
				c, ok := r.TextCaret()
				if !ok || c.Y < in.Bounds.Y-1 || c.Y+c.H > in.Bounds.Y+in.Bounds.H+1 {
					t.Errorf("text %v: the caret is at %v (%v) in %v", scale, c, ok, in.Bounds)
				}
			})
		}
	}
}

func TestNewWithoutAProgramLeavesRoomToType(t *testing.T) {
	d := device{"small", 320, 568, 24, 0, 16, 0}
	r := openNew(t, d, func(b *phonetest.Backend) {
		has := b.On["agent-readiness"]
		b.On["agent-readiness"] = func(m string, p map[string]any) (any, error) {
			if m == "devbox" {
				return map[string]any{}, nil
			}
			return has(m, p)
		}
	})
	r.SetPreferences(ui.Preferences{TextScale: 1.8})
	r.shows("No agent program is installed on devbox.")
	r.tap(newField)
	for _, bottom := range []float32{253, 336} {
		r.typing(bottom)
		n, ok := r.AccessNamed(newField)
		if b := n.Bounds; !ok || !r.Focused(newField) || b.H < 45 || b.Y < d.top || b.Y+b.H > d.h-bottom {
			t.Errorf("keyboard %.0f, focus %v, field %+v", bottom, r.Focused(newField), b)
		}
	}
	r.Type("Fix login")
	r.settle()
	r.tap("Choose another machine")
	r.pick("Use laptop")
	r.typing(d.bottom)
	r.shows("62% left. Full again at 18:00.")
}

func TestNewSmallKeyboardKeepsMore(t *testing.T) {
	r := openNew(t, device{name: "small", w: 320, h: 568})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.shows("web")
	r.typing(253)
	for _, name := range []string{"Close", "Agent: Claude", "Folder: web on devbox", "More", "Start"} {
		node, ok := r.AccessNamed(name)
		if !ok {
			t.Fatalf("No control for %s", name)
		}
		b := node.Bounds
		if b.X < 0 || b.X+b.W > 320 || b.Y+b.H > 315 || b.W < 44 || b.H < 44 {
			t.Errorf("%s is at %v", name, b)
		}
	}
	r.tap("More")
	r.sees("Work on a copy")
	r.back()
	r.typing(0)
	r.sees("Another folder")
	r.sees("Open a terminal instead")
}

func TestHomeTypingOnAFold(t *testing.T) {
	d := device{name: "fold", w: 701, h: 841, top: 24, bottom: 20}
	r := openAsk(t, d, func(b *phonetest.Backend) {
		b.Fold = phone.Fold{Posture: appui.Tabletop, Hinge: appui.Rect{Y: d.h / 2, W: d.w}, Separating: true}
	})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	if field, ok := r.AccessNamed(homeField); !ok || field.Placeholder != "Your task" {
		t.Errorf("The task field shows %q", field.Placeholder)
	}
	r.typing(336)
	r.sees("Start work")
	start := r.box("Start")
	for _, name := range []string{"Folder: web on devbox", "Agent: Claude", "Start"} {
		b := r.box(name)
		if b.W < 44 || b.H < 44 || b.Y != start.Y || b.Y+b.H > d.h-336 {
			t.Errorf("%s is at %v, Start is at %v", name, b, start)
		}
	}
	r.write(homeField, "Fix login")
	r.typing(d.bottom)
	r.sees("Fix login")
}

func TestDeniedStartKeepsTheDraftAboveTheKeyboard(t *testing.T) {
	r := openNew(t, device{name: "small", w: 320, h: 568, top: 20}, func(b *phonetest.Backend) {
		b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false}, Table: "[hosts.my-phone]"}
	})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.shows("devbox does not let this device start programs.")
	r.write(newField, "Update the packages")
	for _, high := range []float32{253, 336} {
		r.typing(high)
		bottom := float32(24)
		for _, name := range []string{newField, "How to allow", "Start"} {
			n, ok := r.AccessNamed(name)
			b := n.Bounds
			t.Logf("keyboard %.0f, %s at %v", high, name, b)
			if !ok || b.W < 44 || b.H < 44 || b.Y < bottom || b.Y+b.H > 568-high {
				t.Fatalf("%s at %v, available from %.0f to %.0f", name, b, bottom, 568-high)
			}
			if name == "Start" && !n.Disabled {
				t.Fatal("Start is available without permission.")
			}
			bottom = b.Y + b.H
		}
	}
	r.typing(0)
	r.sees("devbox does not let this device start programs.")
	r.sees("Update the packages")
	r.tap("How to allow")
	r.sees("allow = [..., \"open\"]")
}
