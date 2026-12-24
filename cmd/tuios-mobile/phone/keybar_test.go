//go:build mygo0

package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type sizedPane struct {
	typedPane
	cols, rows int
}

func (p *sizedPane) Fit(cols, rows int) { p.cols, p.rows = cols, rows }

type barBackend struct {
	safeBackend
	pane     *sizedPane
	prefix   prefixSet
	verbs    []string
	verbSeen chan string
}

func (b *barBackend) OpenPane(string, string, string, func()) Pane { return b.pane }

func (b *barBackend) Call(_, verb string, _ map[string]any, out any) error {
	if set, ok := out.(*prefixSet); ok && verb == "list-keys" {
		*set = b.prefix
	}
	return nil
}

func (b *barBackend) Do(_, verb string, params map[string]any) (map[string]any, error) {
	side, _ := params["side"].(string)
	b.verbSeen <- strings.TrimSpace(verb + " " + side)
	return map[string]any{"window_id": "w9", "name": "new"}, nil
}

type barRig struct {
	t   *testing.T
	a   *App
	b   *barBackend
	tt  *ui.Tester
	now time.Time
}

func barApp(t *testing.T, w, h int, items ...dc.AttentionItem) *barRig {
	t.Helper()
	safe := safeApp(t, w, h, items...)
	b := &barBackend{pane: &sizedPane{typedPane: typedPane{artPane: artPane{termview.New(40, 30, TermPalette(NewStyle(true)), nil)}}}, verbSeen: make(chan string, 8),
		prefix: prefixSet{Leader: "ctrl+a", Keys: map[string][]string{"split_vertical": {"v"}, "new_window": {"c"}}}}
	b.machine = safe.b.machine
	_, _ = b.pane.t.Write([]byte(strings.Repeat("line\r\n", 60) + "$ "))
	r := &barRig{t: t, b: b, now: time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC)}
	r.a = New(b, Hooks{}, Settings{FitPanes: true})
	r.a.Now = func() time.Time { return r.now }
	r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code"}, false)
	r.tt = ui.NewTesterWith(r.a.View, w, h, ui.TesterOptions{Dark: true})
	r.tt.SetInsets(24, 0, 300, 0)
	r.pass(time.Second)
	return r
}

func (r *barRig) pass(d time.Duration) {
	r.now = r.now.Add(d)
	r.tt.Advance(d)
	frames(r.tt)
}

func (r *barRig) tap(name string) {
	r.t.Helper()
	at := box(r.t, r.tt, name)
	r.tt.FingerDown(at.X+at.W/2, at.Y+at.H/2)
	r.tt.Frame()
	r.tt.FingerUp(at.X+at.W/2, at.Y+at.H/2)
	frames(r.tt)
}

func (r *barRig) verb(want string) {
	r.t.Helper()
	select {
	case got := <-r.b.verbSeen:
		if got != want {
			r.t.Fatalf("the app ran %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		r.t.Fatalf("the app did not run %q: %q", want, r.tt.Texts())
	}
	r.pass(time.Millisecond)
}

// TestTrayKeepsThePromptInSight: the open tray moves the prompt line above
// itself, and the pane keeps the size that it had.
func TestTrayKeepsThePromptInSight(t *testing.T) {
	r := barApp(t, 393, 852)
	prompt := func() float32 {
		t.Helper()
		for _, n := range r.tt.AccessAll() {
			if strings.Contains(n.Name, "$") && strings.Contains(n.Name, "line") {
				return n.Bounds.Y + n.Bounds.H
			}
		}
		t.Fatalf("no terminal: %q", r.tt.Texts())
		return 0
	}
	cols, rows, was := r.b.pane.cols, r.b.pane.rows, prompt()
	for _, name := range []string{"Actions", "Prefix", "Arrows"} {
		r.tap(name)
		r.pass(time.Second)
		if end := prompt(); end > r.a.tray.top {
			t.Errorf("%s: the terminal ends at %v, under the tray at %v", name, end, r.a.tray.top)
		}
		if r.b.pane.cols != cols || r.b.pane.rows != rows {
			t.Errorf("%s: the pane is %d by %d now, it was %d by %d", name, r.b.pane.cols, r.b.pane.rows, cols, rows)
		}
	}
	r.tap("Arrows")
	r.pass(time.Second)
	if end := prompt(); !same(end, was) {
		t.Errorf("with the tray shut the terminal ends at %v, it was %v", end, was)
	}
}

// TestModifierLock: a tap holds ctrl for one key, a double tap holds it until
// the next tap.
func TestModifierLock(t *testing.T) {
	r := barApp(t, 393, 852)
	r.tap("Keyboard")
	r.tap("ctrl")
	r.tt.Type("a")
	r.tt.Type("a")
	r.pass(time.Second)
	r.tap("ctrl")
	r.pass(100 * time.Millisecond)
	r.tap("ctrl")
	r.tt.Type("b")
	r.tt.Type("b")
	r.pass(time.Second)
	r.tap("ctrl")
	r.tt.Type("c")
	if got := r.b.pane.got; got != "\x01a\x02\x02c" {
		t.Fatalf("the pane got %q", got)
	}
}

// TestArrowKeyDrag: a drag on the arrow key sends the arrow of its direction
// at once and again while the finger stays, and opens no tray.
func TestArrowKeyDrag(t *testing.T) {
	r := barApp(t, 393, 852)
	at := box(t, r.tt, "Arrows")
	x, y := at.X+at.W/2, at.Y+at.H/2
	r.tt.FingerDown(x, y)
	r.tt.Frame()
	r.tt.FingerMove(x, y-20)
	r.tt.Frame()
	if got := r.b.pane.got; got != "\x1b[A" {
		t.Fatalf("a drag up sent %q", got)
	}
	r.pass(holdWait)
	if got := r.b.pane.got; !strings.HasPrefix(got, "\x1b[A\x1b[A") {
		t.Fatalf("a held drag sent %q", got)
	}
	r.tt.FingerUp(x, y-20)
	frames(r.tt)
	sent := r.b.pane.got
	r.pass(time.Second)
	if r.b.pane.got != sent || r.a.tray.kind != trayShut {
		t.Fatalf("after the finger lifted the pane got %q, tray %v", r.b.pane.got, r.a.tray.kind)
	}
}

// TestPrefixShowsTheKeysOfTheMachine: the tray shows the prefix and the keys
// that the machine has now, a tap and the typed key run the action, and Send
// types the prefix into the pane.
func TestPrefixShowsTheKeysOfTheMachine(t *testing.T) {
	r := barApp(t, 393, 852)
	r.tap("Actions")
	r.tap("Prefix")
	until(t, r.tt, "the tray does not show the keys", func() bool { return r.tt.HasText("Send Ctrl+A") && r.tt.HasText("v") })
	r.tap("Split right")
	r.verb("split-window right")
	r.tap("Keyboard")
	r.tap("Actions")
	r.tap("Prefix")
	r.tt.Type("c")
	r.verb("new-window")
	if got := r.b.pane.got; got != "" {
		t.Fatalf("the pane got the key after the prefix: %q", got)
	}
	r.tap("Actions")
	r.tap("Prefix")
	r.tap("Send ctrl+a")
	if got := r.b.pane.got; got != "\x01" {
		t.Fatalf("Send typed %q", got)
	}
}

// TestCloseAsksFirst: Close pane closes nothing before the person says so.
func TestCloseAsksFirst(t *testing.T) {
	r := barApp(t, 1280, 800)
	r.tap("Actions")
	r.tap("Close pane")
	if !r.tt.HasText("Close the pane reader?") || len(r.b.verbSeen) > 0 {
		t.Fatalf("no question before the close: %q", r.tt.Texts())
	}
}

// TestBarAnswersOnlyThePromptItShows: Reject and Allow show for a request the
// Inbox can answer. A tap that began on another key, or on the request
// before, answers nothing.
func TestBarAnswersOnlyThePromptItShows(t *testing.T) {
	ask := func(id string) dc.AttentionItem {
		return dc.AttentionItem{ID: id, Kind: dc.AttentionApproval, Session: "web", Window: "w1", RequestID: "req-" + id, Summary: "Bash: go test ./..."}
	}
	r := barApp(t, 393, 852)
	if _, ok := r.tt.Access("Allow"); ok {
		t.Fatal("Allow shows with no request")
	}
	r.b.items(ask("one"))
	r.tt.Frame()
	r.tt.Frame()
	r.tap("Allow")
	if n := len(r.b.sentAnswers()); n != 0 {
		t.Fatalf("a tap as the request came answered it: %d", n)
	}
	r.pass(time.Second)
	at := box(t, r.tt, "Allow")
	x, y := at.X+at.W/2, at.Y+at.H/2
	r.tt.FingerDown(x, y)
	r.tt.Frame()
	r.b.items(ask("two"))
	r.pass(time.Second)
	r.tt.FingerUp(x, y)
	r.pass(time.Second)
	if n := len(r.b.sentAnswers()); n != 0 {
		t.Fatalf("a tap that began on the first request answered the second: %d", n)
	}
	r.tap("Allow")
	until(t, r.tt, "Allow does not answer", func() bool { return len(r.b.sentAnswers()) == 1 })
	if got := r.b.sentAnswers()[0]; got.Request != "req-two" || got.Decision != dc.DecideOnce {
		t.Fatalf("Allow answered %v", got)
	}
	risky := ask("three")
	risky.Risk = []string{"deletes files"}
	r.b.items(risky)
	r.pass(time.Second)
	if at, ok := r.tt.Access("Allow"); ok {
		t.Fatalf("Allow shows for a request to review first: %v", at.Bounds)
	}
}

// TestHeldArrowRepeats: a tap sends an arrow once. A held one repeats, and
// stops when the finger lifts or the system takes it.
func TestHeldArrowRepeats(t *testing.T) {
	r := barApp(t, 1280, 800)
	at := box(t, r.tt, "left")
	x, y := at.X+at.W/2, at.Y+at.H/2
	r.tap("left")
	r.pass(time.Second)
	if got := r.b.pane.got; got != "\x1b[D" {
		t.Fatalf("a tap sent %q", got)
	}
	for _, lift := range []func(){func() { r.tt.FingerUp(x, y) }, r.tt.FingerCancel} {
		r.b.pane.got = ""
		r.tt.FingerDown(x, y)
		for range 140 {
			r.pass(10 * time.Millisecond)
		}
		if n := strings.Count(r.b.pane.got, "\x1b[D"); n < 14 || n > 21 {
			t.Fatalf("a held arrow sent %d arrows", n)
		}
		lift()
		frames(r.tt)
		r.b.pane.got = ""
		r.pass(time.Second)
		if r.b.pane.got != "" {
			t.Fatalf("after the finger the pane got %q", r.b.pane.got)
		}
	}
}
