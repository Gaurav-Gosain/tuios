package editor

import (
	"errors"
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/uitest"
)

type workshop struct {
	bad    bool
	wait   chan struct{}
	closed chan struct{}
	last   Order
	mouse  chan ui.Mouse
	opened int
}

func (w *workshop) Make(o Order) (Made, error) {
	w.last = o
	if w.wait != nil {
		<-w.wait
	}
	if w.bad {
		return Made{}, errors.New("the app started, but it does not show your page.")
	}
	return Made{App: w}, nil
}
func (w *workshop) Copy(o Order) (Copied, error) {
	w.last = o
	return Copied{Name: "shop-" + o.System + ".zip", Opened: o.System == "linux"}, nil
}
func (w *workshop) First(string) bool   { return w.wait != nil }
func (w *workshop) Open()               { w.opened++ }
func (w *workshop) Show() string        { return "Your app is ~/shop" }
func (w *workshop) CopyCommand() string { return "Copied: ~/shop" }
func (w *workshop) Draw(b *cell.Buffer, at cell.Rect) {
	b.SetString(at.X+2, at.Y+2, "the shop runs", 0)
}
func (w *workshop) Resize(int, int)  {}
func (w *workshop) Mouse(m ui.Mouse) { w.mouse <- m }
func (w *workshop) Ended() bool      { return false }
func (w *workshop) Close()           { w.closed <- struct{}{} }

func TestMakeMyApp(t *testing.T) {
	for _, size := range [][2]int{{150, 44}, {80, 24}} {
		w := &workshop{bad: true, wait: make(chan struct{}), closed: make(chan struct{}, 9), mouse: make(chan ui.Mouse, 9)}
		woken := make(chan struct{}, 99)
		e, h := host(t, Options{Source: []byte(secretApp), Make: w, Wake: func() { woken <- struct{}{} }}, size[0], size[1])
		until := func(want string) {
			t.Helper()
			for limit := time.After(10 * time.Second); ; {
				h.Send(ui.Event{})
				if strings.Contains(h.Text(), want) {
					return
				}
				select {
				case <-woken:
				case <-limit:
					t.Fatalf("no %q:\n%s", want, h.Text())
				}
			}
		}
		click(t, h, "Make my app")
		until("This takes a minute")
		has(t, h, "Making your app for")
		close(w.wait)
		until("does not work yet")
		w.wait = nil
		has(t, h, "The app started")
		if strings.Contains(h.Text(), "works") && !strings.Contains(h.Text(), "not") || strings.Contains(h.Text(), "Open it now") {
			t.Fatalf("a broken app looks finished:\n%s", h.Text())
		}
		w.bad = false
		click(t, h, "Try again")
		until("the shop runs")
		has(t, h, "works", "running")
		if string(w.last.Source) != string(e.Source()) || w.last.Cols < 30 {
			t.Fatalf("made another app: %+v", w.last)
		}
		click(t, h, "the shop runs")
		if m := <-w.mouse; m.X != 2 || m.Y != 2 {
			t.Fatalf("the click is at %d, %d in the app", m.X, m.Y)
		}
		click(t, h, "Open it now")
		if w.opened != 1 {
			t.Fatal("Open it now does nothing")
		}
		click(t, h, "Linux")
		click(t, h, "Save a copy")
		if has(t, h, "This goes to your friend"); w.last.System != "" && w.last.System != "linux" {
			t.Fatal("a copy came before the list of what is in it")
		}
		saveCopy(t, h)
		until("shop-linux.zip")
		if s := string(w.last.Source); strings.Contains(s, "587") || strings.Contains(s, "sales.csv") {
			t.Fatalf("the copy has private things:\n%s", s)
		}
		click(t, h, "My own")
		click(t, h, "Mac")
		click(t, h, "Save a copy")
		if has(t, h, "This goes to your friend"); w.last.System != "" && w.last.System != "linux" {
			t.Fatal("a copy came before the list of what is in it")
		}
		saveCopy(t, h)
		until("shop-mac.zip")
		has(t, h, "cannot open it")
		if s := string(w.last.Source); !strings.Contains(s, "587") || strings.Contains(s, "sales.csv") {
			t.Fatalf("the copy with her own numbers:\n%s", s)
		}
		h.Press("esc")
		<-w.closed
		has(t, h, "Your app")
	}
}

func saveCopy(t *testing.T, h *uitest.Host) {
	t.Helper()
	for strings.Contains(h.Text(), "Show more") {
		has(t, h, "more lines below")
		click(t, h, "Show more")
	}
	for _, label := range []string{"Save this copy", "Save it"} {
		if strings.Contains(h.Text(), label) {
			click(t, h, label)
			return
		}
	}
	t.Fatalf("no way to save:\n%s", h.Text())
}
