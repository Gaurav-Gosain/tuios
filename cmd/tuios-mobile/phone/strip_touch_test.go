//go:build mygo0

package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type stripBackend struct {
	tilesBackend
	apart bool
}

func (b *stripBackend) Windows(string, string) ([]dc.WindowRow, error) {
	var ws []dc.WindowRow
	for i := 1; i <= 14; i++ {
		w := dc.WindowRow{ID: "w" + itoa(i), Title: "shell " + itoa(i), Workspace: 1, Focused: i == 1}
		if b.apart {
			w.Workspace = i
		}
		ws = append(ws, w)
	}
	return ws, nil
}

// TestFingerOnTheStrips: a drag to the side moves the workspaces of a tablet
// and the panes of a phone with the finger and opens nothing. A flick goes on,
// a tap that stops it opens nothing, and a tap opens the one under the finger.
func TestFingerOnTheStrips(t *testing.T) {
	for _, c := range []struct {
		name, prefix string
		w, h         int
		kind         routeKind
	}{{"workspaces", "Workspace ", 1280, 800, routeSession}, {"panes", "shell ", 393, 852, routePane}} {
		t.Run(c.name, func(t *testing.T) {
			b := &stripBackend{tilesBackend: tilesBackend{panes: map[string]*typedPane{}}, apart: c.kind == routeSession}
			a := New(b, Hooks{}, Settings{})
			a.Open(Route{Kind: c.kind, Machine: "m", Session: "s", Window: "w1", Title: "shell 1"}, false)
			tt := ui.NewTesterWith(a.View, c.w, c.h, ui.TesterOptions{Dark: true})
			splitWait(t, tt, c.prefix+"2")
			f := fingerOn(a, tt, 0, 0)
			f.rest()
			at := func(n int) ui.Rect {
				t.Helper()
				r, ok := tt.Access(c.prefix + itoa(n))
				if !ok {
					t.Fatalf("no %s%d: %q", c.prefix, n, tt.Texts())
				}
				return r.Bounds
			}
			home, mark := at(2), at(4)
			f.x, f.y = home.X+home.W/2, home.Y+home.H/2
			f.down()
			f.drag(-90, 0, 30)
			f.rest()
			if moved := mark.X - at(4).X; moved < 78 || moved > 92 {
				t.Fatalf("90 of the finger moved the strip %v", moved)
			}
			f.up()
			f.rest()
			rest := at(4).X
			f.x = home.X + home.W/2
			f.down()
			f.drag(-90, 0, 5)
			f.up()
			lifted := at(4).X
			tt.Advance(48 * time.Millisecond)
			tt.Frame()
			if gone := at(4).X; gone >= lifted || lifted >= rest {
				t.Fatalf("a flick took the strip from %v to %v and then %v", rest, lifted, gone)
			}
			f.tap()
			f.rest()
			if a.top().Window != "w1" {
				t.Fatalf("a drag, a flick or the tap that stops it opened %s", a.top().Window)
			}
			for range 4 {
				f.x = home.X + home.W/2
				f.down()
				f.drag(-140, 0, 5)
				f.up()
				f.rest()
			}
			for range 4 {
				f.rest()
			}
			beside, last := at(13), at(14)
			f.x, f.y = last.X+last.W/2, last.Y+last.H/2
			f.tap()
			for i := 0; i < 80 && a.top().Window != "w14"; i++ {
				frames(tt)
				time.Sleep(time.Millisecond)
			}
			if a.top().Window != "w14" {
				t.Fatalf("a tap on the last one at %v opened %s", last, a.top().Window)
			}
			f.rest()
			if now := at(13); now != beside {
				t.Fatalf("the tap moved the strip from %v to %v", beside, now)
			}
		})
	}
}
