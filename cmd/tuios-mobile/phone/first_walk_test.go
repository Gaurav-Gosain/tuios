package phone_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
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
			r.sees("No terminals are open.")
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

func TestFirstChoicesExplainTheDifference(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		steps := 0
		r := openSet(t, d, phone.Hooks{Feel: func(f phone.Feel) {
			if f == phone.FeelStep {
				steps++
			}
		}}, phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) { b.Machines = nil })
		r.SetPreferences(ui.Preferences{TextScale: 1.6})
		r.settle()
		for _, name := range []string{"Terminals and agents", "Only terminals"} {
			b, ok := r.AccessNamed(name)
			if !ok || b.Description == "" || b.Offscreen || b.Bounds.H < b.UnclippedBounds.H-0.5 {
				t.Errorf("%s: %s at %v has description %q", d.name, name, b.Bounds, b.Description)
			}
		}
		r.tap("Only terminals")
		if steps != 1 {
			t.Errorf("%d ticks for one choice", steps)
		}
	}
}

func TestFirstPairSpokenOnce(t *testing.T) {
	ready := make(chan struct{})
	r := openSet(t, anIPhone, phone.Hooks{}, phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) {
		m := b.Machines[0]
		b.Machines = nil
		b.OnPair = func(ctx context.Context, _, _ string, step func(phone.PairStep)) (phone.Paired, error) {
			step(phone.PairStep{Machine: "devbox", Check: "482913"})
			select {
			case <-ctx.Done():
				return phone.Paired{}, ctx.Err()
			case <-ready:
			}
			b.Change(func() { b.Machines = []phone.Machine{m} })
			return phone.Paired{Name: "devbox"}, nil
		}
	})
	r.UseScreenReader()
	r.tap("Terminals and agents")
	r.SetClipboard("tuios://pair?example")
	r.tap("Paste")
	r.waits("482 913")
	r.settle()
	code := strings.Join(r.Announcements(), " ")
	close(ready)
	if !strings.Contains(code, "devbox") || strings.Count(code, "4 8 2 9 1 3") != 1 {
		t.Errorf("comparison announced %q", code)
	}
	r.waits("devbox is connected.")
	r.settle()
	if spoken := strings.Join(r.Announcements(), " "); strings.Count(spoken, "devbox is connected.") != 1 {
		t.Errorf("connection announced %q", spoken)
	}
}

func TestPhoneNoticeLeavesPromptVisible(t *testing.T) {
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) { b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "build"}} })
	r.a.SetTab(phone.TabTerminal)
	r.until("first pane", func() bool { return r.onScreen("Terminal build") })
	const text = "Allowed once for auth-refresh"
	r.a.Toast(text)
	r.waits(text)
	r.settle()
	if note, ok := r.Find(text); !ok || note.Y+note.H > r.box("Terminal build").Y {
		t.Errorf("the notice at %v covers terminal output", note)
	}
}

func TestFirstFileTextAndPicture(t *testing.T) {
	r := open(t, anIPhone)
	r.walk("More", "Files", "web", "README.md")
	r.waits("The site and its sign-in.")
	r.waits("The sign-in page")
	if strings.Contains(strings.Join(r.Texts(), ""), "\ufffc") {
		t.Error("the picture has a separate replacement character")
	}
	var copied string
	r.a.Hooks.Copy = func(text string) { copied = text }
	r.tap("Copy the code")
	if strings.TrimSpace(copied) != "go run ./cmd/web" {
		t.Errorf("copied %q", copied)
	}
}

func TestFirstAnswerSpoken(t *testing.T) {
	r := open(t, anIPhone)
	r.UseScreenReader()
	r.Advance(phone.AskSettle)
	r.tap("Allow once")
	r.waits("Allowed once for auth-refresh")
	r.settle()
	if spoken := strings.Join(r.Announcements(), " "); strings.Count(spoken, "Allowed once for auth-refresh") != 1 {
		t.Errorf("answer announced %q", spoken)
	}
}

func TestLargePairKeepsOpenHomeVisible(t *testing.T) {
	for _, d := range []device{{name: "phone", w: 393, h: 852, top: 59, bottom: 34}, {name: "tablet", w: 1024, h: 768, top: 24, bottom: 20}} {
		t.Run(d.name, func(t *testing.T) {
			l := newLens("")
			r := pairRig(t, d, l.hooks(), &pairing{state: dc.TransportUp})
			r.SetPreferences(ui.Preferences{TextScale: 1.6})
			r.settle()
			l.code.Set("tuios://pair?x")
			r.waits("studio is connected.")
			r.settle()
			b, ok := r.AccessNamed("Open Home")
			if !ok || b.Offscreen || b.Bounds.H < 44 || b.Bounds.H+0.5 < b.UnclippedBounds.H {
				t.Errorf("Open Home at %v, visible %v", b.UnclippedBounds, b.Bounds)
			}
			if second, ok := r.Find("Start work"); !ok || second.Y+second.H > b.Bounds.Y {
				t.Errorf("second choice at %v", second)
			}
		})
	}
}
