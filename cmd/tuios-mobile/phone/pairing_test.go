package phone_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type lens struct {
	code *ui.Signal[string]
	on   int
}

func newLens(code string) *lens { return &lens{code: ui.NewSignal(code)} }

func (l *lens) hooks() phone.Hooks {
	return phone.Hooks{ScanDone: func() { l.on-- }, Scan: func(found func(string)) ui.Element {
		l.on++
		ui.Watch(l.code.Get, func(code, _ string) {
			if code != "" {
				found(code)
			}
		})
		return ui.Box().Label("lens")
	}}
}

type pairing struct {
	fail  []error
	hold  chan struct{}
	state dc.TransportState
	was   string
	left  bool
}

func (p *pairing) on(b *phonetest.Backend) {
	b.OnPair = func(ctx context.Context, _, _ string, step func(phone.PairStep)) (phone.Paired, error) {
		step(phone.PairStep{Machine: "studio", Check: "482913"})
		if p.hold != nil {
			select {
			case <-p.hold:
			case <-ctx.Done():
				return phone.Paired{}, ctx.Err()
			}
		}
		if len(p.fail) > 0 {
			err := p.fail[0]
			p.fail = p.fail[1:]
			return phone.Paired{}, err
		}
		return phone.Paired{Name: "studio", Was: p.was, Waits: p.left}, nil
	}
	b.Machines = append(b.Machines, phone.Machine{Name: "studio", Status: dc.TransportStatus{State: p.state}})
}

func (r *rig) waits(text string) {
	r.t.Helper()
	r.until("no "+text, func() bool { return r.HasText(text) })
}

func (r *rig) called(verb string) (out []string) {
	for _, c := range r.b.Calls() {
		if strings.HasPrefix(c, verb+" ") {
			out = append(out, strings.TrimPrefix(c, verb+" "))
		}
	}
	return out
}

func (r *rig) into(name, text string) {
	r.t.Helper()
	f, ok := r.AccessByRole(ui.RoleTextField, name)
	if !ok {
		r.t.Fatalf("no field %q: %q", name, r.Texts())
	}
	r.ClickAt(f.Bounds.Center())
	r.Key(ui.Cmd, ui.KeyA)
	r.Type(text)
	r.settle()
}

func pairRig(t *testing.T, d device, h phone.Hooks, p *pairing) *rig {
	t.Helper()
	r := openWith(t, d, h, p.on)
	r.tap("More")
	r.tap("Add a machine")
	return r
}

// TestAimFrameIsSquareAndCentered: a code is square, so the frame a person
// aims with is square, in the middle of the camera and whole on the screen,
// on a phone and a tablet held either way.
func TestAimFrameIsSquareAndCentered(t *testing.T) {
	for _, size := range [][2]float32{{402, 874}, {874, 402}, {360, 640}, {640, 360}, {800, 1280}, {1280, 800}} {
		r := openWith(t, device{w: size[0], h: size[1]}, newLens("").hooks())
		r.a.SetTab(phone.TabMore)
		r.a.OpenPair()
		r.settle()
		cam, _ := r.AccessNamed("Camera")
		aim, ok := r.AccessNamed("Aim here")
		if !ok {
			t.Fatalf("%v: nothing to aim with: %q", size, r.Texts())
		}
		c, b := cam.UnclippedBounds, aim.UnclippedBounds
		if b.W-b.H > 0.6 || b.H-b.W > 0.6 || b.W < 120 {
			t.Errorf("%v: the aim frame is %v by %v, want a square of 120 or more", size, b.W, b.H)
		}
		if dx, dy := b.X+b.W/2-c.X-c.W/2, b.Y+b.H/2-c.Y-c.H/2; dx*dx > 1 || dy*dy > 1 {
			t.Errorf("%v: the aim frame %v is not in the middle of the camera %v", size, b, c)
		}
		if b.Y+b.H > size[1] {
			t.Errorf("%v: the aim frame %v leaves the screen", size, b)
		}
	}
}

// TestTheCameraRunsOnlyInSight: another page, another main screen and a sheet
// stop the camera, and the page starts it again.
func TestTheCameraRunsOnlyInSight(t *testing.T) {
	l := newLens("")
	r := pairRig(t, aPhone, l.hooks(), &pairing{})
	runs := func(want int, when string) {
		t.Helper()
		if l.on != want {
			t.Fatalf("%s: %d cameras run, want %d", when, l.on, want)
		}
	}
	runs(1, "on the page")
	r.tap("Type an address")
	runs(0, "on the page over it")
	r.back()
	runs(1, "back on the page")
	r.tap("Home")
	runs(0, "on Home")
	r.tap("More")
	runs(1, "on More again")
	r.back()
	runs(0, "after the page")
}

// TestAnotherCodeIsNotPaired: a code that is not from tuios pair gets one
// explanation and pairs nothing. The right code then pairs with no tap.
func TestAnotherCodeIsNotPaired(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			p, l := &pairing{hold: make(chan struct{}), state: dc.TransportUp}, newLens("https://example.com/menu")
			r := pairRig(t, d, l.hooks(), p)
			r.waits("This is not a code from tuios pair.")
			if n := strings.Count(strings.Join(r.Texts(), "\n"), "This is not a code from tuios pair."); n != 1 || len(r.called("pair")) != 0 {
				t.Fatalf("%d explanations and %q paired", n, r.called("pair"))
			}
			l.code.Set("tuios://pair?x")
			r.waits("482 913")
			r.sees("Check that studio shows the same code.")
			if l.on != 0 {
				t.Fatal("the camera scans while a pairing waits")
			}
			close(p.hold)
			r.waits("studio is connected.")
			r.tap("Open Home")
			r.sees("2 need you")
			r.tap("More")
			r.sees("Search all actions")
			r.hides("studio is connected.")
		})
	}
}

// TestUsedCodeIsNotTriedAgain: after a code is refused, the camera can still
// see it. Scan again must not send it again.
func TestUsedCodeIsNotTriedAgain(t *testing.T) {
	l := newLens("tuios://pair?old")
	r := pairRig(t, aPhone, l.hooks(), &pairing{state: dc.TransportUp, fail: []error{&phone.PairError{Fault: phone.PairUsed, Text: "This code does not work any more.", Machine: "studio"}}})
	r.waits("This code does not work any more.")
	r.tap("Scan again")
	r.waits("This is the old code.")
	if got := r.called("pair"); len(got) != 1 {
		t.Fatalf("paired %q", got)
	}
	l.code.Set("tuios://pair?new")
	r.waits("studio is connected.")
}

// TestFailedPairingWaitsForTryAgain: the camera still sees the code after a
// pairing fails. The app shows the error until the person taps Try again.
func TestFailedPairingWaitsForTryAgain(t *testing.T) {
	r := pairRig(t, aPhone, newLens("tuios://pair?x").hooks(), &pairing{state: dc.TransportUp, fail: []error{&phone.PairError{Fault: phone.PairUnreachable, Text: "The app cannot reach studio.", Machine: "studio"}}})
	r.waits("The app cannot reach studio.")
	r.settle()
	if got := r.called("pair"); len(got) != 1 {
		t.Fatalf("paired %q, want one try until a tap", got)
	}
	r.tap("Try again")
	r.waits("studio is connected.")
}

// TestNameInUseAsksForAnotherName: the machine keeps a pairing under the name
// this device sends. The person gives another name and the same code goes
// again.
func TestNameInUseAsksForAnotherName(t *testing.T) {
	r := openWith(t, aPhone, newLens("").hooks(), (&pairing{state: dc.TransportUp, fail: []error{phone.ErrNameInUse}}).on)
	r.a.OpenLink("tuios://pair?x")
	r.waits("Name of this device")
	r.hides("Or paste the link")
	r.tap("Try again")
	r.waits("studio is connected.")
	if got := r.called("pair"); len(got) != 2 || got[0] != "tuios://pair?x " || got[1] != "tuios://pair?x My-Phone-2" {
		t.Fatalf("paired %q", got)
	}
}

// TestNoCameraStillPairs: without the camera the app says why, opens the
// settings, and pairs with a pasted link. A wrong link stays in the field.
func TestNoCameraStillPairs(t *testing.T) {
	opened := 0
	h := newLens("").hooks()
	h.Camera = func() phone.CameraState { return phone.CameraOff }
	h.CameraSettings = func() { opened++ }
	r := pairRig(t, aPhone, h, &pairing{state: dc.TransportUp})
	r.tap("Open the device settings")
	if opened != 1 {
		t.Fatal("the button does not open the settings")
	}
	r.SetClipboard("a shopping list")
	r.tap("Paste")
	r.sees("The clipboard has no link from tuios pair.")
	r.into("Link from tuios pair", "studio.local")
	r.tap("Connect")
	r.sees("This is not a link from tuios pair.")
	if f, _ := r.AccessByRole(ui.RoleTextField, "Link from tuios pair"); len(r.called("pair")) != 0 || f.Value != "studio.local" {
		t.Fatalf("a wrong link: %q in the field, paired %q", f.Value, r.called("pair"))
	}
	r.tap("More")
	r.tap("Add a machine")
	r.hides("This is not a link")
}

// TestAWrongLinkLeavesTheBoxInSight: the words about a wrong link come over the
// box, and the box and Connect stay over the keyboard.
func TestAWrongLinkLeavesTheBoxInSight(t *testing.T) {
	const keyboard = 336
	h := newLens("").hooks()
	h.Camera = func() phone.CameraState { return phone.CameraOff }
	h.CameraSettings = func() {}
	r := pairRig(t, aPhone, h, &pairing{state: dc.TransportUp})
	r.SetInsets(59, 0, 34, 0)
	r.settle()
	r.into("Link from tuios pair", "use a copy")
	phone.KeyboardMoves(r.Tester, ui.Insets{Top: 59, Bottom: 34}, keyboard, func(float32) {})
	inSight := func(when string) {
		t.Helper()
		f, ok := r.AccessByRole(ui.RoleTextField, "Link from tuios pair")
		b, there := r.AccessByRole(ui.RoleButton, "Connect")
		if !ok || !there {
			t.Fatalf("%s: no box or no button: %q", when, r.Texts())
		}
		if edge := aPhone.h - keyboard; f.Bounds.Y+f.Bounds.H > edge || b.Bounds.H < 44 || b.Bounds.Y+b.Bounds.H > edge {
			t.Errorf("%s: the box %v and Connect %v are not over %v", when, f.Bounds, b.Bounds, edge)
		}
	}
	if f, ok := r.AccessByRole(ui.RoleTextField, "Link from tuios pair"); ok {
		r.Scroll(ui.Point{X: 200, Y: 300}, 0, f.Bounds.Y+f.Bounds.H+8-(aPhone.h-keyboard))
		r.settle()
	}
	inSight("before")
	if err := r.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	r.sees("This is not a link from tuios pair.")
	r.pass(time.Second)
	inSight("after")
}

func TestPastedLinkPairsAtOnce(t *testing.T) {
	r := pairRig(t, aPhone, phone.Hooks{}, &pairing{state: dc.TransportUp})
	r.sees("Copy the link that it shows, and paste it here.")
	r.SetClipboard(" tuios://pair?x\n")
	r.tap("Paste")
	r.waits("studio is connected.")
	if got := r.called("pair"); len(got) != 1 || got[0] != "tuios://pair?x " {
		t.Fatalf("paired %q", got)
	}
}

// TestTheCameraIsAskedForOnce: the page asks for the camera one time, and
// scans when the person allows it.
func TestTheCameraIsAskedForOnce(t *testing.T) {
	state, asked := phone.CameraAsk, 0
	h := newLens("").hooks()
	h.Camera, h.AskCamera = func() phone.CameraState { return state }, func() { asked++ }
	r := pairRig(t, aPhone, h, &pairing{})
	r.a.Redraw()
	r.settle()
	if _, ok := r.AccessNamed("Aim here"); asked != 1 || ok {
		t.Fatalf("asked %d times, scanning %v", asked, ok)
	}
	state = phone.CameraOn
	r.a.Redraw()
	r.settle()
	if _, ok := r.AccessNamed("Aim here"); !ok {
		t.Fatal("no camera after the person allowed it")
	}
}

// TestCancelStopsThePairing: Cancel goes back to the scanner, and a late
// answer changes nothing on the screen.
func TestCancelStopsThePairing(t *testing.T) {
	r := pairRig(t, aPhone, newLens("tuios://pair?x").hooks(), &pairing{hold: make(chan struct{})})
	r.waits("482 913")
	r.tap("Cancel")
	for range 20 {
		r.settle()
	}
	if _, ok := r.AccessNamed("Aim here"); !ok || len(r.called("pair")) != 1 {
		t.Fatalf("no scanner after Cancel, or another pairing: %q %q", r.Texts(), r.called("pair"))
	}
	r.hides("canceled")
}

// TestSavedIsNotConnected: a machine that is saved and does not connect says
// so, with what to do.
func TestSavedIsNotConnected(t *testing.T) {
	r := pairRig(t, aPhone, phone.Hooks{}, &pairing{state: dc.TransportConnecting})
	r.a.OpenLink("tuios://pair?x")
	r.waits("studio is saved.")
	m := &r.b.Machines[3]
	m.Status.State, m.Advice = dc.TransportDown, "Join the same Wi-Fi network as studio."
	r.a.Redraw()
	r.settle()
	r.sees("studio is saved, but it is not connected.")
	r.sees(m.Advice)
	r.tap("Try again")
	if got := r.called("retry"); len(got) != 1 || got[0] != "studio" {
		t.Fatalf("retried %q", got)
	}
	r.tap("Done")
	r.sees("Search all actions")
}

// TestTheLastPageNamesTheCommand: when the machine holds back a part of what
// this device may do, the last page of the pairing says the one command to run
// there. When nothing waits, it says nothing of it.
func TestTheLastPageNamesTheCommand(t *testing.T) {
	for _, left := range []bool{true, false} {
		r := pairRig(t, aPhone, phone.Hooks{}, &pairing{state: dc.TransportUp, left: left})
		r.a.OpenLink("tuios://pair?x")
		r.waits("studio is connected.")
		if got := r.HasText("tuios config apply"); got != left {
			t.Errorf("a step is left: %v, and the page names the command: %v", left, got)
		}
	}
}

// TestAPairingEndsOnAnotherPage: the person looks at something else while the
// machine takes the device. A line says so, and the page starts anew.
func TestAPairingEndsOnAnotherPage(t *testing.T) {
	p := &pairing{hold: make(chan struct{}), state: dc.TransportUp}
	r := pairRig(t, aPhone, phone.Hooks{}, p)
	r.a.OpenLink("tuios://pair?x")
	r.waits("482 913")
	r.tap("Home")
	close(p.hold)
	r.waits("studio is saved.")
	r.sees("2 need you")
}

// TestARenamedMachineKeepsItsMessages: a machine that pairs again under
// another name keeps the messages that wait for it.
func TestARenamedMachineKeepsItsMessages(t *testing.T) {
	var kept sync.Map
	unsent := func() string {
		data, _ := kept.Load("unsent")
		return string(data.([]byte))
	}
	h := phone.Hooks{Keep: func(name string, data []byte) error { kept.Store(name, data); return nil }}
	r := openWith(t, aPhone, h, (&pairing{state: dc.TransportUp, was: "laptop"}).on)
	if err := r.a.KeepUnsent(phone.BuildInbox(r.b.Machines, "").Working[1], "waits", "No answer"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unsent(), "\"laptop\"") {
		t.Fatalf("kept %s", unsent())
	}
	r.a.OpenLink("tuios://pair?x")
	r.waits("studio is connected.")
	if got := unsent(); !strings.Contains(got, "\"studio\"") || strings.Contains(got, "\"laptop\"") {
		t.Fatalf("kept %s", got)
	}
}

// TestAFailedAddressStays: an address that does not connect stays in its
// field with the reason. A pairing link in the field pairs.
func TestAFailedAddressStays(t *testing.T) {
	r := openWith(t, aPhone, phone.Hooks{}, (&pairing{state: dc.TransportUp}).on, func(b *phonetest.Backend) {
		b.OnAdd = func(string, string) (string, error) { return "", errors.New("Not connected. Check the address.") }
	})
	r.tap("More")
	r.tap("Add a machine")
	r.tap("Type an address")
	r.into("Address", "me@192.0.2.7")
	r.tap("Connect")
	r.waits("Not connected. Check the address.")
	if got := r.called("add"); len(got) != 1 || got[0] != "192.0.2.7 me" {
		t.Fatalf("added %q", got)
	}
	if f, _ := r.AccessByRole(ui.RoleTextField, "Address"); f.Value != "me@192.0.2.7" {
		t.Fatalf("the field has %q", f.Value)
	}
	r.into("Address", "tuios://pair?x")
	r.tap("Connect")
	r.waits("studio is connected.")
	if !r.back() {
		t.Fatal("Back does nothing")
	}
	r.sees("Search all actions")
}

func TestAnAddressConnects(t *testing.T) {
	r := openWith(t, aPhone, phone.Hooks{}, (&pairing{state: dc.TransportUp}).on, func(b *phonetest.Backend) {
		b.OnAdd = func(string, string) (string, error) { return "studio", nil }
	})
	r.tap("More")
	r.tap("Add a machine")
	r.tap("Type an address")
	r.into("Address", "studio.local")
	r.tap("Connect")
	r.waits("studio is connected.")
	r.tap("Open Home")
	r.sees("2 need you")
}

// TestDeviceNameFitsTheMachine: tuios pair takes a name of letters, digits,
// dots, dashes and underscores, and a phone's model has spaces and more.
func TestDeviceNameFitsTheMachine(t *testing.T) {
	for in, want := range map[string]string{
		"SM-X910": "SM-X910", "Pixel 9 Pro": "Pixel-9-Pro", " Galaxy (Tab)  S9+ ": "Galaxy-Tab-S9", "\n\t": "", "日本": "", "a日b": "a-b",
	} {
		if got := phone.DeviceName(in); got != want {
			t.Errorf("DeviceName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := phone.DeviceName(strings.Repeat("a", 90)); len(got) != 32 {
		t.Errorf("a long name has %d characters, want 32", len(got))
	}
}

func TestNextName(t *testing.T) {
	for name, want := range map[string]string{"SM-X910": "SM-X910-2", "SM-X910-2": "SM-X910-3", "Pixel-9": "Pixel-10", "tablet": "tablet-2"} {
		if got := phone.NextName(name); got != want {
			t.Errorf("%s becomes %s, want %s", name, got, want)
		}
	}
}

func TestATextMovesWithItsMachine(t *testing.T) {
	move := phone.RenamedKey("me", "studio")
	for k, want := range map[string]string{"me\x00web\x00w1": "studio\x00web\x00w1", "thread-me\x00web\x00w1": "thread-studio\x00web\x00w1", "thread-not-me\x00web\x00w1": "thread-not-me\x00web\x00w1"} {
		if got := move(k); got != want {
			t.Errorf("%q moves to %q, want %q", k, got, want)
		}
	}
}

func TestScannerPausesAndIgnoresLateCodes(t *testing.T) {
	l := newLens("")
	h := l.hooks()
	scan := h.Scan
	var found func(string)
	h.Scan = func(fn func(string)) ui.Element {
		found = fn
		return scan(fn)
	}
	r := pairRig(t, aPhone, h, &pairing{})
	late := found
	r.a.SetAway(true)
	r.settle()
	if l.on != 0 {
		t.Error("The scanner stayed open while the app was away.")
	}
	r.a.SetAway(false)
	r.settle()
	if l.on != 1 {
		t.Fatal("The scanner did not start on return.")
	}
	late("tuios://pair?old")
	r.settle()
	if l.on != 1 {
		t.Fatal("A late code from the old scanner stopped the current scan.")
	}
	l.code.Set("tuios://pair?new")
	r.until("the new scan", func() bool { return len(r.called("pair")) > 0 })
	if got := r.called("pair"); len(got) != 1 || !strings.HasPrefix(got[0], "tuios://pair?new ") {
		t.Fatalf("The scanner used %q.", got)
	}
}

func TestPairExplainsAnInvalidName(t *testing.T) {
	r := openWith(t, aPhone, newLens("").hooks(), (&pairing{state: dc.TransportUp, fail: []error{phone.ErrNameInUse}}).on)
	r.a.OpenLink("tuios://pair?x")
	r.waits("Name of this device")
	r.settle()
	r.into("Name of this device", "...")
	r.sees("Use a letter from A to Z or a number.")
	r.into("Name of this device", "den")
	r.hides("Use a letter from A to Z or a number.")
	r.sees("You can use the same code.")
}
