package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func TestKeyBarOverflowAndLatch(t *testing.T) {
	p, tt := scrollPhone(t, "")
	tt.FingerDown(140, 200)
	tt.FingerUp(140, 200)
	frames(tt)
	for _, label := range []string{"esc", "tab", "ctrl", "alt", "left", "right", "up", "down", "More keys", "Keyboard"} {
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > 393 {
			t.Fatalf("%s %v %v", label, r, tt.Texts())
		}
	}
	if err := tt.Click("ctrl"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if p.t.Latched() != termview.ModCtrl {
		t.Fatal("Ctrl did not latch")
	}
	tt.Type("c")
	tt.Type("c")
	if p.got != "\x03c" {
		t.Fatalf("got %q", p.got)
	}
	if err := tt.Click("More keys"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if err := tt.Click("pgup"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if p.got != "\x03c\x1b[5~" {
		t.Fatalf("got %q", p.got)
	}
}

func TestDragSelectionAndPaste(t *testing.T) {
	b := &tilesBackend{panes: map[string]*typedPane{}}
	var copied string
	a := New(b, Hooks{Copy: func(s string) { copied = s }}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "shell"}, false)
	tt := ui.NewTester(a.View, 393, 852)
	frames(tt)
	p := b.panes["one"]
	_, _ = p.t.Write([]byte("\x1b[?2004h" + strings.Repeat("x", 32) + "abc def ghi\r\nmore"))
	frames(tt)
	r, ok := tt.Find(strings.Repeat("x", 32) + "abc def\nghi\nmore")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.FingerDown(r.X+310, r.Y+19)
	tt.Advance(time.Second)
	tt.Frame()
	tt.FingerUp(r.X+310, r.Y+19)
	if got := p.t.SelectedText(); got != "def" {
		t.Fatalf("long press selected %q", got)
	}
	frames(tt)
	for _, d := range []struct {
		name   string
		dx, dy float32
	}{{"Selection start", -32, 0}, {"Selection end", -288, 18}} {
		r, ok := tt.Find(d.name)
		if !ok {
			t.Fatalf("%s missing %v", d.name, tt.Texts())
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.FingerDown(x, y)
		for i := 1; i <= 4; i++ {
			tt.FingerMove(x+d.dx*float32(i)/4, y+d.dy*float32(i)/4)
			tt.Frame()
		}
		tt.FingerUp(x+d.dx, y+d.dy)
		frames(tt)
	}
	if err := tt.Click("Copy"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if copied != "abc def ghi" {
		t.Fatalf("copied %q", copied)
	}
	tt.SetClipboard(copied)
	p.t.SelectWord(p.t.PointAt(0, 2))
	frames(tt)
	if err := tt.Click("Paste"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if p.got != "\x1b[200~abc def ghi\x1b[201~" {
		t.Fatalf("got %q", p.got)
	}
}

type keyboardBackend struct {
	*tilesBackend
	connected bool
}

func (b *keyboardBackend) Snapshot() Snapshot {
	return Snapshot{Keyboard: b.connected}
}

func TestTabletShortcutFocus(t *testing.T) {
	b := &keyboardBackend{tilesBackend: &tilesBackend{panes: map[string]*typedPane{}}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routeSession, Machine: "m", Session: "s", Title: "s"}, false)
	tt := ui.NewTester(a.View, 1280, 800)
	for end := time.Now().Add(5 * time.Second); len(b.panes) < 3; tt.Frame() {
		if time.Now().After(end) {
			t.Fatal("missing panes")
		}
		time.Sleep(time.Millisecond)
	}
	frames(tt)
	for _, label := range []string{"home", "pgup", "pgdn"} {
		if r, ok := tt.Find(label); !ok || r.W < 58 {
			t.Fatalf("%s bounds %v", label, r)
		}
	}
	b.connected = true
	frames(tt)
	if tt.HasText("esc") {
		t.Fatal("key bar stayed visible")
	}
	x, y := tile(t, tt, "one")
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	frames(tt)
	tt.Key(ui.Ctrl, ui.KeyTab)
	for end := time.Now().Add(5 * time.Second); a.top().Window != "two"; {
		if time.Now().After(end) {
			t.Fatal("Ctrl+Tab did not focus pane two")
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	tt.Key(ui.Ctrl, ui.KeyC)
	frames(tt)
	b.want(t, "", "\x03", "")
	a.Set.DisabledShortcuts = map[string]bool{"ctrl+tab": true}
	frames(tt)
	tt.Key(ui.Ctrl, ui.KeyTab)
	frames(tt)
	tt.Key(ui.Ctrl, ui.KeyC)
	frames(tt)
	b.want(t, "", "\x03\t\x03", "")
	b.connected = false
	frames(tt)
	if !tt.HasText("esc") {
		t.Fatal("key bar did not return")
	}
}

func TestShortcutSettings(t *testing.T) {
	b := &tilesBackend{panes: map[string]*typedPane{}}
	var saved Settings
	a := New(b, Hooks{SaveSettings: func(s Settings) { saved = s }}, Settings{})
	a.SetTab(TabSettings)
	tt := ui.NewTester(a.View, 393, 852)
	frames(tt)
	if err := tt.Click("Hardware shortcuts"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if err := tt.Click("Ctrl+Tab"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	a = New(b, Hooks{}, saved)
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "shell"}, false)
	tt = ui.NewTester(a.View, 393, 852)
	frames(tt)
	tt.FingerDown(120, 200)
	tt.FingerUp(120, 200)
	frames(tt)
	tt.Key(ui.Ctrl, ui.KeyTab)
	frames(tt)
	tt.Key(ui.Ctrl, ui.KeyC)
	frames(tt)
	if got := b.panes["one"].got; got != "\t\x03" {
		t.Fatalf("got %q", got)
	}
	p := b.panes["one"]
	for _, keys := range appui.DefaultChords {
		for _, key := range keys {
			a.Set.DisabledShortcuts[key] = true
		}
	}
	frames(tt)
	for id, keys := range appui.DefaultChords {
		for _, key := range keys {
			mods, k, ok := parseChord(key)
			ev, enc := keyEvent(ui.InputEvent{Key: k, Mods: mods})
			want := string(p.t.Key(ev))
			p.got = ""
			tt.Key(mods, k)
			frames(tt)
			if !ok || !enc || want == "" || p.got != want {
				t.Errorf("%s sent %q, want %q", id, p.got, want)
			}
		}
	}
}

func TestTerminalTouchTargets(t *testing.T) {
	for _, w := range []int{390, 1280} {
		_, tt := scrollPhone(t, "")
		tt.SetSize(w, 800)
		frames(tt)
		for _, k := range []string{"esc", "tab", "ctrl", "alt", "left", "right", "up", "down", "Keyboard"} {
			b := box(t, tt, k)
			if b.H < 44 || b.W < 44 {
				t.Errorf("width %d, %s has bounds %v", w, k, b)
			}
		}
	}
}

func TestTabletSettingsUseTheDetailSpace(t *testing.T) {
	a := New(&artBackend{}, Hooks{}, Settings{})
	a.SetTab(TabSettings)
	tt := ui.NewTester(a.View, 1280, 800)
	frames(tt)
	if tt.HasText("Choose an agent or a pane.") {
		t.Fatal(tt.Texts())
	}
	look, notifications := box(t, tt, "Look"), box(t, tt, "Notifications")
	if notifications.X < 600 || !same(look.Y, notifications.Y) {
		t.Fatalf("Look %v, Notifications %v", look, notifications)
	}
	click(t, tt, "Always")
	if a.Set.KeyBar != KeyBarAlways {
		t.Fatal(a.Set.KeyBar)
	}
}
