package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func countOf(r *barRig, name string) (n int) {
	for _, i := range r.AccessAll() {
		if i.Name == name && !i.Offscreen && i.Bounds.W > 0 {
			n++
		}
	}
	return n
}

// TestViewOnlyShowsOnce: with two panes beside each other, one of them says that
// this device may only look.
func TestViewOnlyShowsOnce(t *testing.T) {
	r := twoPanes(t)
	r.b.Change(func() {
		r.b.Machines[0].Rights = phone.Rights{May: map[string]bool{"list": true, "write": false}, Table: "[hosts.phone]"}
	})
	r.a.Redraw()
	r.Advance(time.Second)
	if n := countOf(r, "How to allow"); n != 1 {
		t.Errorf("How to allow shows %d times", n)
	}
}

// TestALostMachineTakesNoReason: while the machine is away, a question over its
// terminal offers no answer at all.
func TestALostMachineTakesNoReason(t *testing.T) {
	r := open(t, aPhone)
	r.a.Open(phone.Route{Kind: phone.RoutePane, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	r.settle()
	if !r.named("Reject and say why") {
		t.Fatalf("no reason to give while the machine is there: %q", r.Texts())
	}
	r.b.Change(func() { r.b.Machines[0] = phonetest.Down(r.b.Machines[0]) })
	r.a.Redraw()
	r.settle()
	for _, name := range []string{"Allow once", "Reject", "Reject and say why"} {
		if r.named(name) {
			t.Errorf("%s shows while the machine is away", name)
		}
	}
}

// TestDetailsOfALostMachine keeps the original reply available to copy without displaying it.
func TestDetailsOfALostMachine(t *testing.T) {
	const words = "Verb file-stat has no parameter hold"
	var copied string
	r := openWith(t, aPhone, phone.Hooks{Copy: func(text string) { copied = text }}, func(b *phonetest.Backend) {
		b.Machines[1] = phonetest.Down(b.Machines[1])
		b.Machines[1].Status.Detail = words
		b.Machines[1].Status.Text = words
		b.Machines[1].Advice = ""
	})
	r.machine(r.b.Machines[1].Name)
	r.hides(words)
	r.sees("Check the address")
	r.tap("Details")
	r.hides(words)
	r.sees("copy the connection details")
	r.tap("Copy the details")
	if copied != words {
		t.Errorf("the clipboard has %q", copied)
	}
}

// TestACarriedCardLeavesItsPlaceDim: the place of a card that is under the finger
// is paler than before.
func TestACarriedCardLeavesItsPlaceDim(t *testing.T) {
	r := theBoard(t, aTablet)
	from := r.spot("Add a dark mode to the settings page")
	more := r.starts("More for Add a dark mode to the settings page").Bounds
	ink := func() uint8 {
		img, low, high := r.Image(), uint8(255), uint8(0)
		k := float32(img.Bounds().Dx()) / aTablet.w
		for x := more.X * k; x < (more.X+more.W)*k; x++ {
			c := img.RGBAAt(int(x), int((more.Y+more.H/2)*k)).R
			low, high = min(low, c), max(high, c)
		}
		return high - low
	}
	before := ink()
	r.FingerDown(from)
	r.Advance(800 * time.Millisecond)
	r.FingerMove(ui.Point{X: from.X, Y: from.Y - 20})
	r.Advance(100 * time.Millisecond)
	r.FingerMove(ui.Point{X: aTablet.w - 120, Y: aTablet.h - 120})
	r.Advance(time.Second)
	if now := ink(); now == 0 || now > before/2 {
		t.Errorf("the place has %d of ink under the finger and %d at rest", now, before)
	}
}
