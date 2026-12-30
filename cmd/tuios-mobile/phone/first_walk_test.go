package phone_test

import (
	"context"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestFirstTerminal opens the sole session on a newly paired machine without an extra trip through Home.
func TestFirstTerminal(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		t.Run(d.name, func(t *testing.T) {
			lens := newLens("")
			r := openSet(t, d, lens.hooks(), phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) {
				initial := b.Machines[0]
				initial.State.Sessions = initial.State.Sessions[:1]
				b.Machines = nil
				plainPanes(b)
				b.OnPair = func(_ context.Context, _, _ string, step func(phone.PairStep)) (phone.Paired, error) {
					step(phone.PairStep{Machine: "devbox", Check: "482913"})
					b.Change(func() { b.Machines = []phone.Machine{initial} })
					return phone.Paired{Name: "devbox"}, nil
				}
			})
			r.tap("Only terminals")
			if lens.on != 1 {
				t.Error("the scanner needs a second tap")
				r.tap("Scan the code")
			}
			lens.code.Set("tuios://pair?example")
			r.waits("devbox is connected.")
			r.noAgents()
			r.tap("Open terminal")
			r.until("the new terminal", func() bool { return r.b.Pane("w1") != nil })
			if r.did("new-session") || r.did("new-window") {
				t.Fatal("opening a terminal created another one")
			}
			r.back()
			r.hides("devbox is connected.")
		})
	}
}

// TestFirstCamera keeps the permission prompt behind the Scan action on a new installation.
func TestFirstCamera(t *testing.T) {
	var asks int
	state := phone.CameraAsk
	h := newLens("").hooks()
	h.Camera = func() phone.CameraState { return state }
	h.AskCamera = func() { asks++ }
	r := openSet(t, anIPhone, h, phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) { b.Machines = nil })
	r.tap("Only terminals")
	if asks != 0 || !r.named("Paste") {
		t.Fatal("choosing a mode must leave Paste available without asking for camera access")
	}
	r.tap("Scan the code")
	if asks != 1 {
		t.Fatal("Scan must ask once")
	}
	state = phone.CameraOn
	r.a.Redraw()
	r.settle()
	if !r.named("Aim here") || asks != 1 {
		t.Fatal("the camera did not start after approval")
	}
}

// TestFirstSessionChoice checks empty and busy machines after pairing without a camera.
func TestFirstSessionChoice(t *testing.T) {
	for _, n := range []int{0, 2} {
		var created asked
		r := openSet(t, anIPhone, phone.Hooks{}, phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) {
			m := b.Machines[0]
			m.State.Sessions = m.State.Sessions[:n]
			b.Machines = nil
			plainPanes(b)
			created = ask(b, "new-session", map[string]any{"session": "home", "window_id": "w1"}, func() {
				b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "home"}}
			})
			b.OnPair = func(_ context.Context, _, _ string, _ func(phone.PairStep)) (phone.Paired, error) {
				b.Change(func() { b.Machines = []phone.Machine{m} })
				return phone.Paired{Name: "devbox"}, nil
			}
		})
		r.tap("Only terminals")
		r.SetClipboard("tuios://pair?example")
		r.tap("Paste")
		r.waits("devbox is connected.")
		if r.did("new-session") || r.did("new-window") {
			t.Fatal("pairing started a shell")
		}
		if n == 0 {
			r.tap("Start a terminal")
			if created.next(r)["name"] != "home" {
				t.Fatal("wrong session")
			}
			r.until("first shell", func() bool { return r.onScreen("Terminal build") })
		} else {
			r.tap("Open Home")
			r.sees("web")
			r.sees("api")
		}
	}
}
