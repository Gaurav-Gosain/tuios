//go:build mygo0

package phone

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type pairBackend struct {
	artBackend
	names   chan string
	fail    []error
	retried []string
	list    []Machine
	hold    chan struct{}
	was     string
	addErr  error
	added   [2]string
}

func (b *pairBackend) Add(_ context.Context, addr, user string) (string, error) {
	b.added = [2]string{addr, user}
	return addr, b.addErr
}

func (b *pairBackend) Snapshot() Snapshot { return Snapshot{Machines: b.list} }
func (b *pairBackend) DeviceName() string { return "SM-X910" }
func (b *pairBackend) Retry(name string)  { b.retried = append(b.retried, name) }

func (b *pairBackend) Pair(ctx context.Context, _, name string, step func(PairStep)) (Paired, error) {
	step(PairStep{Machine: "studio", Check: "482913"})
	if b.hold != nil {
		select {
		case <-b.hold:
		case <-ctx.Done():
			return Paired{}, ctx.Err()
		}
	}
	var err error
	if len(b.fail) > 0 {
		err, b.fail = b.fail[0], b.fail[1:]
	}
	b.names <- name
	if err != nil {
		return Paired{}, err
	}
	return Paired{Name: "studio", Was: b.was}, nil
}

func waitFor(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !tt.HasText(text); tt.Frame() {
		if time.Now().After(end) {
			t.Fatalf("no text %q: %q", text, tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
}

func box(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	a, ok := tt.Access(name)
	if !ok {
		t.Fatalf("no element %q: %q", name, tt.Texts())
	}
	return a.Bounds
}

func same(a, b float32) bool { return math.Abs(float64(a-b)) < 0.6 }

func fakeCamera(c *ui.Context, _ func(string)) ui.Element { return ui.Box(c.Key("lens")) }

// TestAimFrameIsSquareAndCentered: a code is square, so the frame a person
// aims with is square, in the middle of the camera and whole on the screen,
// on a phone and a tablet held either way.
func TestAimFrameIsSquareAndCentered(t *testing.T) {
	for _, size := range [][2]int{{393, 852}, {852, 393}, {360, 640}, {640, 360}, {800, 1280}, {1280, 800}} {
		a := New(&pairBackend{}, Hooks{Scan: fakeCamera}, Settings{})
		a.SetTab(TabMachines)
		a.Open(Route{Kind: routePair}, false)
		tt := ui.NewTesterWith(a.View, size[0], size[1], ui.TesterOptions{Dark: true})
		frames(tt)
		cam, aim := box(t, tt, "Camera"), box(t, tt, "Aim here")
		if !same(aim.W, aim.H) || aim.W < 120 {
			t.Errorf("%v: the aim frame is %v by %v, want a square of 120 or more", size, aim.W, aim.H)
		}
		if !same(aim.X+aim.W/2, cam.X+cam.W/2) || !same(aim.Y+aim.H/2, cam.Y+cam.H/2) {
			t.Errorf("%v: the aim frame %v is not in the middle of the camera %v", size, aim, cam)
		}
		if aim.Y+aim.H > float32(size[1]) {
			t.Errorf("%v: the aim frame %v leaves the screen", size, aim)
		}
	}
}

// TestNameInUseAsksForAnotherName: the machine keeps a pairing under the name
// this device sends. The person gives another name and the same code goes
// again.
func TestNameInUseAsksForAnotherName(t *testing.T) {
	b := &pairBackend{names: make(chan string, 4), fail: []error{ErrNameInUse}, list: studioUp()}
	a := New(b, Hooks{Scan: fakeCamera}, Settings{})
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	a.OpenLink("tuios://pair?x")
	waitFor(t, tt, "Name of this device")
	if got := <-b.names; got != "" {
		t.Fatalf("the first try sends the name %q, want the default", got)
	}
	if tt.HasText("Or paste the link that tuios pair shows.") || tt.HasText("Aim here") {
		t.Fatal("the scanner shows with the name field")
	}
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Paired and connected.")
	if got := <-b.names; got != "SM-X910-2" {
		t.Fatalf("the second try sends the name %q, want SM-X910-2", got)
	}
}

// TestFailedPairingWaitsForTryAgain: the camera still sees the code after a
// pairing fails. The app shows the error until the person taps Try again.
func TestFailedPairingWaitsForTryAgain(t *testing.T) {
	b := &pairBackend{names: make(chan string, 9), fail: []error{&PairError{Fault: PairUnreachable, Text: "The app cannot reach studio.", Machine: "studio"}}, list: studioUp()}
	scan := func(c *ui.Context, got func(string)) ui.Element {
		got("tuios://pair?x")
		return ui.Box(c.Key("lens"))
	}
	a := New(b, Hooks{Scan: scan}, Settings{})
	a.Open(Route{Kind: routePair}, false)
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	waitFor(t, tt, "The app cannot reach studio.")
	frames(tt)
	if n := len(b.names); n != 1 {
		t.Fatalf("the app paired %d times, want one try until a tap", n)
	}
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Paired and connected.")
}

// TestConnectedOverShowsOnlyWhileConnected: the machine screen names the
// address in use, and a machine that is not connected uses none.
func TestConnectedOverShowsOnlyWhileConnected(t *testing.T) {
	m := Machine{Name: "studio", Via: "SSH", Addr: "192.0.2.7:22", Addrs: []string{"192.0.2.7:22", "studio.example:22"}, Status: dc.TransportStatus{State: dc.TransportUp}}
	b := &pairBackend{list: []Machine{m}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routeMachine, Machine: "studio", Title: "studio"}, false)
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	frames(tt)
	if !tt.HasText("Connected over") || !tt.HasText("SSH, 192.0.2.7:22") {
		t.Fatalf("no address in use: %q", tt.Texts())
	}
	m.Status.State, m.Advice = dc.TransportDown, "Turn on Tailscale on this device."
	b.list = []Machine{m}
	frames(tt)
	if tt.HasText("Connected over") {
		t.Fatalf("a machine that is down shows an address in use: %q", tt.Texts())
	}
	if all := strings.Join(tt.Texts(), "\n"); !strings.Contains(all, m.Advice) || !strings.Contains(all, "studio.example:22") {
		t.Fatalf("no advice or no addresses: %q", all)
	}
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	if len(b.retried) != 1 || b.retried[0] != "studio" {
		t.Fatalf("Try again retried %q", b.retried)
	}
}

// TestSegmentsFillTheTrack: each choice in Settings takes a tap over the full
// height of its track, and the choices of a track are equally wide.
func TestSegmentsFillTheTrack(t *testing.T) {
	for _, size := range [][2]int{{393, 1600}, {1280, 1600}} {
		a := New(&pairBackend{}, Hooks{}, Settings{})
		a.SetTab(TabSettings)
		tt := ui.NewTesterWith(a.View, size[0], size[1], ui.TesterOptions{})
		frames(tt)
		for _, group := range [][]string{{"System", "Dark", "Light"}, {"When needed", "Always"}} {
			first := box(t, tt, group[0])
			for i, name := range group {
				r := box(t, tt, name)
				if !same(r.H, segTrack) || !same(r.W, first.W) || !same(r.X, first.X+float32(i)*first.W) {
					t.Errorf("%v: %s is %v, want height %d and the width of %s, %v", size, name, r, segTrack, group[0], first)
				}
			}
		}
	}
}

// TestDeviceNameFitsTheMachine: tuios pair takes a name of letters, digits,
// dots, dashes and underscores, and a phone's model has spaces and more.
func TestDeviceNameFitsTheMachine(t *testing.T) {
	for in, want := range map[string]string{
		"SM-X910": "SM-X910", "Pixel 9 Pro": "Pixel-9-Pro", " Galaxy (Tab)  S9+ ": "Galaxy-Tab-S9", "\n\t": "", "日本": "", "a日b": "a-b",
	} {
		if got := DeviceName(in); got != want {
			t.Errorf("DeviceName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := DeviceName(strings.Repeat("a", 90)); len(got) != 32 {
		t.Errorf("a long name has %d characters, want 32", len(got))
	}
}

func TestTabletDetailMatchesTheTab(t *testing.T) {
	b := &pairBackend{}
	a := New(b, Hooks{}, Settings{})
	tt := ui.NewTester(a.View, 1280, 800)
	frames(tt)
	if !tt.HasText("Pair a machine to get started.") {
		t.Fatal(tt.Texts())
	}
	b.list = []Machine{{Name: "studio", Status: dc.TransportStatus{State: dc.TransportUp}}}
	for tab, want := range map[Tab]string{TabSessions: "Choose a session.", TabMachines: "Choose a machine.", TabAgents: "Choose an agent or a terminal.", TabInbox: "The item you choose opens here."} {
		a.SetTab(tab)
		frames(tt)
		if !tt.HasText(want) {
			t.Fatalf("want %q in %v", want, tt.Texts())
		}
	}
}

func TestOfflineInboxDoesNotClaimAllClear(t *testing.T) {
	b := &pairBackend{list: []Machine{{Name: "studio", Status: dc.TransportStatus{State: dc.TransportDown}}, {Name: "field", Status: dc.TransportStatus{State: dc.TransportUp}}}}
	a := New(b, Hooks{}, Settings{})
	tt := ui.NewTester(a.View, 390, 844)
	for _, filter := range []string{"", "studio", "field"} {
		a.filter = filter
		frames(tt)
		if tt.HasText("Nothing needs you.") != (filter == "field") || tt.HasText("Open Machines to check the connection.") != (filter != "field") {
			t.Fatal(filter, tt.Texts())
		}
	}
}
