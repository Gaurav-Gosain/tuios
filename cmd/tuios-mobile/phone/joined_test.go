package phone_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func joinedTalk(r *rig, scale float32, dark bool) *rig {
	r.t.Helper()
	r.SetScale(2)
	r.SetDark(dark)
	r.SetPreferences(ui.Preferences{TextScale: scale})
	r.b.AddWeb().Hooks(&r.a.Hooks)
	m := r.b.Machines[0]
	ag := &m.State.Agents[2]
	r.a.OpenAlert(phone.Row{Machine: m.Name, Agent: ag, State: ag.State})
	r.until("conversation", func() bool { return r.named("Conversation menu") && r.named("Previous message of mine") })
	r.settle()
	return r
}

func joinedCheck(t *testing.T, r *rig, phase string) {
	t.Helper()
	muted := r.a.Settings().Mutes("devbox", "w4")
	f := r.TextInputState()
	t.Logf("%s button=%t menu=%t preview=%t stop=%t muted=%t active=%t draft=%q calls=%v actions=%v", phase, r.Focused("Conversation menu"), r.named("Checkpoints"), r.Focused("Preview"), r.Focused("Stop"), muted, f.Active, f.Text, r.b.Calls(), r.b.Acts())
	if muted || r.Focused("Stop") || r.Focused("Mute this agent") || r.did("prompt") || r.did("send-keys") || strings.Contains(strings.Join(r.b.Acts(), " "), "send-keys") {
		t.Errorf("%s reached Mute or Stop", phase)
	}
}

func joinedOpen(t *testing.T, r *rig) {
	t.Helper()
	if err := r.Focus("Conversation menu"); err != nil {
		t.Fatal(err)
	}
	r.Key(0, ui.KeyEnter)
	r.settle()
}

func joinedPress(t *testing.T, r *rig, d device, mode string) {
	t.Helper()
	if mode == "up" {
		b := r.box("Conversation menu").Center()
		r.Press(b, 0)
		r.Release(b)
		r.settle()
	} else {
		joinedOpen(t, r)
	}
	r.Key(0, ui.KeyEnd)
	r.KeyPress(0, ui.KeyUp)
	if mode != "up" {
		r.KeyRelease(0, ui.KeyUp)
	}
	r.settle()
	r.SetInsets(d.top, d.right, 120, d.left)
	r.settle()
	b := r.box("Preview")
	at := b.Center()
	if d.name == "land" {
		p := ui.Point{X: 738, Y: 200}
		if mode == "left" {
			p = ui.Point{X: 764, Y: 196}
		}
		if b.Contains(p) {
			at = p
		}
	}
	t.Logf("button=%+v Preview=%+v press=%+v", r.box("Conversation menu"), b, at)
	if !r.Focused("Preview") || !b.Contains(at) || at.Y > d.h-120 || at.X > d.w-d.right {
		t.Fatal("Preview is out of reach")
	}
	r.FingerDown(at)
	switch mode {
	case "up":
		r.KeyRelease(0, ui.KeyUp)
		r.Advance(32 * time.Millisecond)
	case "left":
		r.Advance(0)
	case "short", "short-cancel":
		r.Advance(48 * time.Millisecond)
	default:
		r.Advance(160 * time.Millisecond)
	}
	r.SetInsets(d.top, d.right, 175, d.left)
	if mode == "left" {
		r.Advance(0)
		r.Key(0, ui.KeyLeft)
		r.Advance(48 * time.Millisecond)
	} else {
		r.Advance(80 * time.Millisecond)
	}
	if strings.HasSuffix(mode, "cancel") {
		r.FingerCancel()
	} else {
		r.FingerUp(at)
	}
	r.settle()
	joinedCheck(t, r, "release")
	if mode == "up" || mode == "left" {
		if !r.Focused("Conversation menu") {
			t.Error("lost the menu button")
		}
		r.Key(0, ui.KeyEnter)
		r.settle()
		joinedCheck(t, r, "Enter")
		if !r.named("Checkpoints") || !(r.Focused("Changes") || r.Focused("Terminal")) {
			t.Error("Enter did not reopen the menu on its first action")
		}
	} else {
		if item, ok := r.AccessNamed("Add a message"); ok {
			editor := item.Bounds.Center()
			t.Logf("editor=%v", editor)
			r.Press(editor, 0)
			r.Release(editor)
			r.settle()
			r.Type("After")
			r.settle()
		}
		joinedCheck(t, r, "type")
		if f := r.TextInputState(); !f.Active || f.Text != "After" {
			t.Error("lost After")
		}
	}
	for _, verb := range []string{"list-ports", "list-checkpoints", "thread", "review-diff"} {
		if r.did(verb) {
			t.Errorf("unexpected %s", verb)
		}
	}
}

// TestJoinedPress uses the two original landscape touch points for every
// timing and key path. The other layouts exercise their own Preview centers.
func TestJoinedPress(t *testing.T) {
	land := device{"land", 874, 402, 0, 62, 21, 62}
	narrow := device{"narrow", 320, 568, 20, 0, 16, 0}
	mount := testWindow(t)
	run := func(d device, scale float32, dark bool, modes ...string) {
		t.Helper()
		for _, mode := range modes {
			t.Run(fmt.Sprintf("%s-%g-%t/%s", d.name, scale, dark, mode), func(t *testing.T) {
				r := joinedTalk(mount(t, d), scale, dark)
				joinedPress(t, r, d, mode)
			})
		}
	}
	run(land, 1, true, "release", "cancel", "short", "short-cancel", "up", "left")
	run(land, 1.8, false, "up", "left")
	run(narrow, 1, false, "short")
	run(narrow, 1.8, true, "short-cancel")
	run(aPhone, 1, true, "release")
	run(aPhone, 1.8, false, "cancel")
	run(aTablet, 1, false, "up")
	run(aTablet, 1.8, true, "left")
}

func TestJoinedScroll(t *testing.T) {
	for _, x := range []float32{680, 738} {
		for _, move := range []bool{false, true} {
			t.Run(fmt.Sprintf("%g-%t", x, move), func(t *testing.T) {
				d := device{"land", 874, 402, 0, 62, 21, 62}
				r := joinedTalk(open(t, d), 1, true)
				p := r.box("Add a message").Center()
				r.FingerDown(p)
				r.FingerUp(p)
				r.Type("Keep draft")
				r.settle()
				r.Scroll(ui.Point{X: x, Y: 159}, 0, -100)
				r.settle()
				joinedOpen(t, r)
				t.Logf("Changes=%v Checkpoints=%v Messages=%v", r.box("Changes"), r.box("Checkpoints"), r.box("Messages"))
				if !r.Focused("Changes") {
					t.Error("the stationary pointer changed the selection")
				}
				want, call := "Changes", "review-diff"
				if move {
					want, call = "Messages", "thread"
					r.MoveTo(r.box(want).Center())
					r.settle()
				}
				if !r.Focused(want) {
					t.Errorf("lost %s", want)
				}
				r.Key(0, ui.KeyEnter)
				r.settle()
				r.until("destination", func() bool { return r.did("list-checkpoints") || r.did("review-diff") || r.did("thread") })
				joinedCheck(t, r, "Enter")
				if !r.did(call) || r.did("list-checkpoints") {
					t.Errorf("Enter did not open %s", want)
				}
				if !r.back() || !r.Focused("Conversation menu") {
					t.Error("Back missed the button")
				}
			})
		}
	}
}
