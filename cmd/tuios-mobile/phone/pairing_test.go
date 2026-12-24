//go:build mygo0

package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func studioUp() []Machine {
	return []Machine{{Name: "studio", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Up: true}}}
}

type lens struct{ code string }

func (l *lens) scan(c *ui.Context, found func(string)) ui.Element {
	if l.code != "" {
		found(l.code)
	}
	return ui.Box(c.Key("lens"))
}

func pairApp(b *pairBackend, h Hooks, w, height int) (*App, *ui.Tester) {
	b.names = make(chan string, 99)
	a := New(b, h, Settings{})
	a.SetTab(TabMachines)
	a.Open(Route{Kind: routePair}, false)
	tt := ui.NewTesterWith(a.View, w, height, ui.TesterOptions{Dark: true})
	frames(tt)
	return a, tt
}

// TestAnotherCodeIsNotPaired: a code that is not from tuios pair stays in view
// for five seconds. The app says it once and pairs nothing. The right code
// then pairs with no tap.
func TestAnotherCodeIsNotPaired(t *testing.T) {
	b, l := &pairBackend{hold: make(chan struct{}), list: studioUp()}, &lens{code: "https://example.com/menu"}
	_, tt := pairApp(b, Hooks{Scan: l.scan}, 1280, 800)
	for range 50 {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if n := strings.Count(strings.Join(tt.Texts(), "\n"), "This is not a code from tuios pair."); n != 1 || len(b.names) != 0 {
		t.Fatalf("%d explanations and %d pairings, want 1 and 0: %q", n, len(b.names), tt.Texts())
	}
	l.code = "tuios://pair?x"
	waitFor(t, tt, "482 913")
	if !tt.HasText("studio") || !tt.HasText("Check that studio shows the same code.") {
		t.Fatalf("the code shows without the name of its machine: %q", tt.Texts())
	}
	if _, ok := tt.Access("Camera"); ok {
		t.Fatal("the camera scans while a pairing waits")
	}
	close(b.hold)
	waitFor(t, tt, "Paired and connected.")
}

// TestUsedCodeIsNotTriedAgain: after a code is refused, the camera can still
// see it. Scan again must not send it again.
func TestUsedCodeIsNotTriedAgain(t *testing.T) {
	b, l := &pairBackend{list: studioUp(), fail: []error{&PairError{Fault: PairUsed, Text: "This code does not work any more.", Machine: "studio"}}}, &lens{code: "tuios://pair?old"}
	_, tt := pairApp(b, Hooks{Scan: l.scan}, 390, 844)
	waitFor(t, tt, "This code does not work any more.")
	click(t, tt, "Scan again")
	frames(tt)
	if len(b.names) != 1 || !strings.Contains(strings.Join(tt.Texts(), "\n"), "This is the old code.") {
		t.Fatalf("%d pairings with the old code: %q", len(b.names), tt.Texts())
	}
	l.code = "tuios://pair?new"
	waitFor(t, tt, "Paired and connected.")
}

// TestNoCameraStillPairs: without the camera the app says why, opens the
// settings, and pairs with a pasted link. A wrong link stays in the field.
func TestNoCameraStillPairs(t *testing.T) {
	opened := 0
	b := &pairBackend{list: studioUp()}
	h := Hooks{Scan: fakeCamera, Camera: func() CameraState { return CameraOff }, CameraSettings: func() { opened++ }}
	a, tt := pairApp(b, h, 390, 844)
	click(t, tt, "Open the device settings")
	if opened != 1 {
		t.Fatal("the button does not open the settings")
	}
	click(t, tt, "Link from tuios pair")
	tt.Type("studio.local")
	click(t, tt, "Pair")
	if len(b.names) != 0 || a.pair.typed != "studio.local" || !strings.Contains(strings.Join(tt.Texts(), "\n"), "This is not a link from tuios pair.") {
		t.Fatalf("a wrong link: %d pairings, %q in the field, %q", len(b.names), a.pair.typed, tt.Texts())
	}
	a.pair.typed = "tuios://pair?x"
	frames(tt)
	click(t, tt, "Pair")
	waitFor(t, tt, "Paired and connected.")
}

// TestTheCameraIsAskedForOnce: the pairing screen asks for the camera one
// time, and scans when the person allows it.
func TestTheCameraIsAskedForOnce(t *testing.T) {
	state, asked := CameraAsk, 0
	h := Hooks{Scan: fakeCamera, Camera: func() CameraState { return state }, AskCamera: func() { asked++ }}
	_, tt := pairApp(&pairBackend{}, h, 390, 844)
	frames(tt)
	if _, ok := tt.Access("Aim here"); asked != 1 || ok {
		t.Fatalf("asked %d times, scanning %v", asked, ok)
	}
	state = CameraOn
	frames(tt)
	if _, ok := tt.Access("Aim here"); !ok {
		t.Fatal("no camera after the person allowed it")
	}
}

// TestCancelStopsThePairing: Cancel goes back to the scanner, and a late
// answer changes nothing on the screen.
func TestCancelStopsThePairing(t *testing.T) {
	b, l := &pairBackend{hold: make(chan struct{})}, &lens{code: "tuios://pair?x"}
	_, tt := pairApp(b, Hooks{Scan: l.scan}, 390, 844)
	waitFor(t, tt, "482 913")
	click(t, tt, "Cancel")
	for range 20 {
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if _, ok := tt.Access("Aim here"); !ok || len(b.names) != 0 {
		t.Fatalf("no scanner after Cancel, or a pairing went on: %q", tt.Texts())
	}
}

// TestSavedIsNotConnected: a machine that is saved and does not connect says
// so, with what to do.
func TestSavedIsNotConnected(t *testing.T) {
	m := Machine{Name: "studio", Advice: "Join the same Wi-Fi network as studio.", Status: dc.TransportStatus{State: dc.TransportConnecting}}
	b := &pairBackend{list: []Machine{m}}
	a, tt := pairApp(b, Hooks{}, 390, 844)
	a.OpenLink("tuios://pair?x")
	waitFor(t, tt, "studio is saved.")
	m.Status.State = dc.TransportDown
	b.list = []Machine{m}
	frames(tt)
	if !tt.HasText("studio is saved, but it is not connected.") || !tt.HasText(m.Advice) {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	click(t, tt, "Try again")
	if len(b.retried) != 1 {
		t.Fatalf("Try again retried %q", b.retried)
	}
}

// TestARenamedMachineKeepsItsText: a machine that pairs again under another
// name keeps the drafts and the messages that wait for it.
func TestARenamedMachineKeepsItsText(t *testing.T) {
	b := &pairBackend{list: studioUp(), was: "me"}
	a, tt := pairApp(b, Hooks{}, 390, 844)
	old := Route{Machine: "me", Session: "web", Window: "w1"}
	now := Route{Machine: "studio", Session: "web", Window: "w1"}
	*a.draft("thread-" + old.key()) = "half a thought"
	*a.draft("thread-" + Route{Machine: "not-me", Session: "web", Window: "w1"}.key()) = "other"
	if err := a.out.add(Unsent{ID: "1", Machine: "me", Session: "web", Window: "w1", Text: "waits", State: sendRefused}); err != nil {
		t.Fatal(err)
	}
	a.OpenLink("tuios://pair?x")
	waitFor(t, tt, "Paired and connected.")
	if got := *a.draft("thread-" + now.key()); got != "half a thought" {
		t.Fatalf("the draft is %q", got)
	}
	if got := *a.draft("thread-" + Route{Machine: "not-me", Session: "web", Window: "w1"}.key()); got != "other" {
		t.Fatalf("the draft of another machine is %q", got)
	}
	if list := a.unsentFor(now); len(list) != 1 || list[0].Text != "waits" {
		t.Fatalf("the messages of the machine: %v", a.out.all())
	}
}

func TestNextName(t *testing.T) {
	for name, want := range map[string]string{"SM-X910": "SM-X910-2", "SM-X910-2": "SM-X910-3", "Pixel-9": "Pixel-10", "tablet": "tablet-2"} {
		if got := nextName(name); got != want {
			t.Errorf("%s becomes %s, want %s", name, got, want)
		}
	}
}

// TestAFailedAddressStays: an address that does not connect stays in its
// field with the reason. A pairing link in the field pairs.
func TestAFailedAddressStays(t *testing.T) {
	b := &pairBackend{addErr: ErrOpenPane, list: studioUp()}
	a, tt := pairApp(b, Hooks{}, 390, 844)
	a.Open(Route{Kind: routeAdd}, false)
	a.add.addr = "me@192.0.2.7"
	frames(tt)
	click(t, tt, "Connect")
	waitFor(t, tt, ErrOpenPane.Error())
	if b.added != [2]string{"192.0.2.7", "me"} || a.add.addr != "me@192.0.2.7" {
		t.Fatalf("added %q, and the field has %q", b.added, a.add.addr)
	}
	a.add.addr = "tuios://pair?x"
	frames(tt)
	click(t, tt, "Connect")
	waitFor(t, tt, "Paired and connected.")
}

type forgetBackend struct {
	pairBackend
	forgotten chan string
}

func (b *forgetBackend) Forget(name string) error { b.forgotten <- name; return nil }

func TestForgetNeedsConfirmation(t *testing.T) {
	b := &forgetBackend{pairBackend: pairBackend{list: studioUp()}, forgotten: make(chan string, 2)}
	a := New(b, Hooks{}, Settings{})
	a.SetTab(TabMachines)
	a.Open(Route{Kind: routeMachine, Machine: "studio"}, false)
	tt := ui.NewTester(a.View, 390, 844)
	frames(tt)
	click(t, tt, "Forget this machine")
	click(t, tt, "Cancel")
	if len(b.forgotten) != 0 || a.top() == nil {
		t.Fatal("cancel lost the machine")
	}
	click(t, tt, "Forget this machine")
	click(t, tt, "Forget")
	until(t, tt, "machine stays open", func() bool { return a.top() == nil })
	if len(b.forgotten) != 1 || <-b.forgotten != "studio" {
		t.Fatal("wrong machine")
	}
}

func TestRetryShowsProgressUntilTheLinkRecovers(t *testing.T) {
	b := &pairBackend{list: studioUp()}
	b.list[0].Status.State = dc.TransportDown
	a := New(b, Hooks{}, Settings{})
	now := time.Now()
	a.Now = func() time.Time { return now }
	a.SetTab(TabMachines)
	a.Open(Route{Kind: routeMachine, Machine: "studio"}, false)
	tt := ui.NewTester(a.View, 390, 844)
	frames(tt)
	click(t, tt, "Try again")
	if len(b.retried) != 1 || !tt.HasText("Connecting") || tt.HasText("Try again") {
		t.Fatal(b.retried, tt.Texts())
	}
	now = now.Add(2 * time.Second)
	frames(tt)
	click(t, tt, "Try again")
	if len(b.retried) != 2 {
		t.Fatal(b.retried)
	}
	b.list = studioUp()
	frames(tt)
	if tt.HasText("Connecting") || !tt.HasText("Connected") {
		t.Fatal(tt.Texts())
	}
}
