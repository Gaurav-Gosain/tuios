//go:build mygo0

package phone

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type pagerPane struct {
	artPane
	top, step, rows int
	keys            string
}

func (p *pagerPane) Send(b []byte) {
	s := string(b)
	p.top -= p.step * strings.Count(s, "\x1b[<64;")
	p.top += p.step * strings.Count(s, "\x1b[<65;")
	p.top -= strings.Count(s, "\x1b[A")
	p.top += strings.Count(s, "\x1b[B")
	p.keys += s
	p.draw()
}

func (p *pagerPane) draw() {
	var b strings.Builder
	b.WriteString("\x1b[H")
	for i := range p.rows {
		fmt.Fprintf(&b, "\x1b[%dHline %05d", i+1, p.top+i)
	}
	_, _ = p.t.Write([]byte(b.String()))
}

type fingerRig struct {
	a  *App
	tt *ui.Tester
	p  Pane
	x  float32
	y  float32
}

func fingerApp(t *testing.T, p Pane) *fingerRig {
	t.Helper()
	a := New(&artBackend{}, Hooks{}, Settings{})
	r := Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "one"}
	a.panes[r.key()] = p
	a.Open(r, false)
	f := &fingerRig{a: a, p: p, x: 120, y: 300}
	f.tt = ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	frames(f.tt)
	return f
}

func pager(t *testing.T, rows, step int, modes string) (*fingerRig, *pagerPane) {
	t.Helper()
	p := &pagerPane{artPane: artPane{termview.New(40, rows, TermPalette(NewStyle(true)), nil)}, top: 5000, step: step, rows: rows}
	_, _ = p.t.Write([]byte("\x1b[?1049h" + modes))
	p.draw()
	return fingerApp(t, p), p
}

func shell(t *testing.T, rows, lines int) *fingerRig {
	t.Helper()
	p := &typedPane{artPane: artPane{termview.New(40, rows, TermPalette(NewStyle(true)), nil)}}
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "line %05d\r\n", i)
	}
	_, _ = p.t.Write([]byte(b.String() + "$ "))
	return fingerApp(t, p)
}

func (f *fingerRig) first(t *testing.T) int {
	t.Helper()
	frames(f.tt)
	for _, n := range f.tt.AccessAll() {
		at := strings.Index(n.Name, "line ")
		var v int
		if at < 0 {
			continue
		}
		if _, err := fmt.Sscanf(n.Name[at:], "line %05d", &v); err == nil {
			return v
		}
	}
	t.Fatalf("no line shows: %q", f.tt.Texts())
	return 0
}

func (f *fingerRig) drag(dx, dy float32, steps int) {
	x, y := f.x, f.y
	for i := 1; i <= steps; i++ {
		f.tt.Advance(16 * time.Millisecond)
		k := float32(i) / float32(steps)
		f.x, f.y = x+dx*k, y+dy*k
		f.tt.FingerMove(f.x, f.y)
		f.tt.Frame()
	}
}

func (f *fingerRig) down() {
	f.tt.FingerDown(f.x, f.y)
	f.tt.Frame()
}

func (f *fingerRig) rest() {
	for range 20 {
		f.tt.Advance(16 * time.Millisecond)
		f.tt.Frame()
	}
}

func (f *fingerRig) up() {
	f.tt.FingerUp(f.x, f.y)
	f.tt.Frame()
}

func (f *fingerRig) cell() float32 { return 18 * f.a.fontScale }

const mouseModes = "\x1b[?1000h\x1b[?1006h"

// TestTextStaysUnderTheFinger: a drag moves the text by as many rows as the
// finger, slow or quick, whatever a program does for one wheel report.
func TestTextStaysUnderTheFinger(t *testing.T) {
	const far = 198
	for _, c := range []struct {
		name  string
		open  func(*testing.T) *fingerRig
		slack float64
	}{
		{"wheel by 1", func(t *testing.T) *fingerRig { f, _ := pager(t, 20, 1, mouseModes); return f }, 1},
		{"wheel by 3", func(t *testing.T) *fingerRig { f, _ := pager(t, 20, 3, mouseModes); return f }, 2},
		{"wheel by 5", func(t *testing.T) *fingerRig { f, _ := pager(t, 20, 5, mouseModes); return f }, 3},
		{"arrow keys", func(t *testing.T) *fingerRig { f, _ := pager(t, 20, 1, ""); return f }, 1},
		{"history", func(t *testing.T) *fingerRig { return shell(t, 20, 500) }, 1},
	} {
		for _, steps := range []int{90, 5} {
			for _, way := range []float32{1, -1} {
				t.Run(fmt.Sprintf("%s in %d frames %v", c.name, steps, way), func(t *testing.T) {
					f := c.open(t)
					if way < 0 && c.name == "history" {
						f.p.Term().ScrollBy(100)
						frames(f.tt)
					}
					before := f.first(t)
					f.down()
					f.drag(0, way*far, steps)
					f.rest()
					f.up()
					f.rest()
					want := float64(before) - float64(way*(far-fingerSlop)/f.cell())
					if got := float64(f.first(t)); math.Abs(got-want) > c.slack {
						t.Fatalf("the first line went from %d to %v, the finger to %.1f", before, got, want)
					}
				})
			}
		}
	}
}

// TestTallPaneDoesNotJump: a pane with more rows than fit shows its hidden
// rows first and then its history, one row for each row of the finger.
func TestTallPaneDoesNotJump(t *testing.T) {
	for name, open := range map[string]func() *fingerRig{
		"history": func() *fingerRig { return shell(t, 90, 500) },
		"program": func() *fingerRig { f, _ := pager(t, 90, 3, mouseModes); return f },
	} {
		f := open()
		f.y = 200
		before := f.first(t)
		f.down()
		last := before
		for i := range 60 {
			f.drag(0, 9, 1)
			got := f.first(t)
			if got > last+2 || last-got > 3 {
				t.Fatalf("%s: step %d went from line %d to %d", name, i, last, got)
			}
			last = got
		}
		f.rest()
		f.up()
		want := float64(before) - float64((540-fingerSlop)/f.cell())
		if got := float64(f.first(t)); math.Abs(got-want) > 3 {
			t.Fatalf("%s: line %d went to %v, the finger to %.1f", name, before, got, want)
		}
	}
}

// TestLongPressAndDragChoosesText: the selection follows the finger, the text
// stays, and a later drag scrolls and keeps the selection.
func TestLongPressAndDragChoosesText(t *testing.T) {
	f := shell(t, 20, 500)
	f.x = 40
	before := f.first(t)
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	word := f.p.Term().SelectedText()
	if word == "" {
		t.Fatal("a long press chooses no word")
	}
	f.drag(30, 60, 10)
	f.up()
	frames(f.tt)
	text := f.p.Term().SelectedText()
	if strings.Count(text, "\n") < 2 || f.first(t) != before {
		t.Fatalf("dragging from %q chose %q and showed line %d, not %d", word, text, f.first(t), before)
	}
	f.down()
	f.drag(0, 120, 20)
	f.rest()
	f.up()
	if f.p.Term().SelectedText() != text || f.first(t) >= before-3 {
		t.Fatalf("a drag after it chose %q and showed line %d", f.p.Term().SelectedText(), f.first(t))
	}
}

type roomsBackend struct{ tilesBackend }

func (b *roomsBackend) Snapshot() Snapshot {
	return Snapshot{Machines: []Machine{{Name: "m", State: appui.State{Up: true, Opened: 1, Read: 1, Sessions: []dc.SessionRow{{Name: "s"}, {Name: "z"}}}}}}
}

// TestSideSwipe: a long, quick and flat swipe goes to the next pane, and one
// of two fingers to the next session. A slow, short or slanted one stays. In
// a session that shows all its panes, one finger changes nothing.
func TestSideSwipe(t *testing.T) {
	for _, c := range []struct {
		name         string
		kind         routeKind
		down, dx, dy float32
		steps, hands int
		want         string
	}{
		{"quick", routePane, 0, -180, 6, 8, 1, "s two"},
		{"quick back", routePane, 0, 180, 6, 8, 1, "s three"},
		{"slow", routePane, 0, -180, 6, 80, 1, "s one"},
		{"short", routePane, 0, -70, 0, 5, 1, "s one"},
		{"slanted", routePane, 0, -150, 110, 8, 1, "s one"},
		{"scroll then side", routePane, 30, -160, 0, 8, 1, "s one"},
		{"two fingers", routePane, 0, -180, 6, 8, 2, "z one"},
		{"tiles", routeSession, 0, -240, 6, 8, 1, "s "},
		{"tiles, two fingers", routeSession, 0, -180, 6, 8, 2, "z one"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := &roomsBackend{tilesBackend{panes: map[string]*typedPane{}}}
			a := New(b, Hooks{}, Settings{})
			r := Route{Kind: c.kind, Machine: "m", Session: "s"}
			w, h := 393, 852
			if c.kind == routePane {
				r.Window, r.Title = "one", "one"
			} else {
				w, h = 1280, 800
			}
			a.Open(r, false)
			tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: true})
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && len(b.panes) < (w/900)*2+1; tt.Frame() {
				time.Sleep(time.Millisecond)
			}
			frames(tt)
			f := &fingerRig{a: a, tt: tt, x: 290, y: 300}
			if c.kind == routePane && c.dx > 0 {
				f.x = 80
			}
			if c.kind == routeSession {
				f.x, f.y = tile(t, tt, "one")
				f.x += 270
			}
			f.down()
			if c.hands == 2 {
				tt.Finger(1).Down(f.x+40, f.y)
				tt.Frame()
			}
			if c.down > 0 {
				f.drag(0, c.down, 6)
			}
			x, y := f.x, f.y
			for i := 1; i <= c.steps; i++ {
				k := float32(i) / float32(c.steps)
				tt.Advance(16 * time.Millisecond)
				f.x, f.y = x+c.dx*k, y+c.dy*k
				if c.hands == 2 {
					tt.Finger(1).Move(f.x+40, f.y)
				}
				tt.FingerMove(f.x, f.y)
				tt.Frame()
			}
			if c.hands == 2 {
				tt.Finger(1).Up(f.x+40, f.y)
			}
			f.up()
			time.Sleep(30 * time.Millisecond)
			frames(tt)
			if top := a.top(); top.Session+" "+top.Window != c.want {
				t.Fatalf("the swipe shows %q, want %q", top.Session+" "+top.Window, c.want)
			}
		})
	}
}

// TestTapStopsAFlick: the tap that stops moving text does only that.
func TestTapStopsAFlick(t *testing.T) {
	f := shell(t, 20, 500)
	f.down()
	f.drag(0, 150, 5)
	f.up()
	f.tt.Advance(100 * time.Millisecond)
	f.tt.Frame()
	f.tt.FingerDown(f.x, f.y)
	f.tt.Frame()
	at := f.p.Term().Offset()
	f.up()
	f.rest()
	if on, _ := f.tt.TextInputActive(); on || at < 8 || f.p.Term().Offset() < at-1 || f.p.Term().Offset() > at+1 {
		t.Fatalf("the tap left the view %d rows back, not %d, keyboard %v", f.p.Term().Offset(), at, on)
	}
}

// TestTapClicksInAProgram: a tap goes to a program that takes the mouse. A
// drag and a long press do not.
func TestTapClicksInAProgram(t *testing.T) {
	f, p := pager(t, 20, 3, mouseModes)
	f.down()
	f.up()
	frames(f.tt)
	if strings.Count(p.keys, "\x1b[<0;") != 2 || !strings.HasSuffix(p.keys, "m") {
		t.Fatalf("a tap sent %q", p.keys)
	}
	p.keys = ""
	f.down()
	f.drag(0, 60, 10)
	f.rest()
	f.up()
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	frames(f.tt)
	if strings.Contains(p.keys, "\x1b[<0;") {
		t.Fatalf("a drag and a long press sent %q", p.keys)
	}
}

// TestWayBackToTheEnd: scrolled back, a button and typing both go to the end.
func TestWayBackToTheEnd(t *testing.T) {
	for _, rows := range []int{20, 90} {
		f := shell(t, rows, 500)
		before := f.first(t)
		for _, back := range []func(){
			func() { click(t, f.tt, "Go to the end") },
			func() { f.tt.Type("x"); frames(f.tt) },
		} {
			tap := f.y
			f.down()
			f.drag(0, 180, 20)
			f.rest()
			f.up()
			f.y = tap
			if !f.tt.HasText("Latest") || f.first(t) == before {
				t.Fatalf("%d rows: no way back shows at line %d", rows, f.first(t))
			}
			back()
			if f.first(t) != before || f.tt.HasText("Latest") {
				t.Fatalf("%d rows: the view is at line %d, not %d", rows, f.first(t), before)
			}
		}
	}
}

// TestTwoFingersScroll: two fingers that move together scroll as one does.
func TestTwoFingersScroll(t *testing.T) {
	f := shell(t, 20, 500)
	before := f.first(t)
	one, two := f.tt.Finger(0), f.tt.Finger(1)
	one.Down(100, 300)
	two.Down(180, 310)
	f.tt.Frame()
	for i := 1; i <= 20; i++ {
		f.tt.Advance(16 * time.Millisecond)
		one.Move(100, 300+float32(i)*9)
		two.Move(180, 310+float32(i)*9)
		f.tt.Frame()
	}
	f.rest()
	two.Up(180, 490)
	one.Up(100, 480)
	f.rest()
	if got := before - f.first(t); got < 8 || got > 11 || f.a.fontScale != 1 {
		t.Fatalf("a drag of 10 rows with two fingers moved %d, text at %v", got, f.a.fontScale)
	}
}

// TestPinchSizesText: the text grows with the fingers and nothing scrolls,
// also when one finger lifts before the other.
func TestPinchSizesText(t *testing.T) {
	f, p := pager(t, 20, 3, mouseModes)
	one, two := f.tt.Finger(0), f.tt.Finger(1)
	one.Down(150, 300)
	f.tt.Frame()
	two.Down(210, 300)
	f.tt.Frame()
	last := f.a.fontScale
	for i := 1; i <= 20; i++ {
		f.tt.Advance(16 * time.Millisecond)
		one.Move(150-float32(i)*2, 300)
		two.Move(210+float32(i)*2, 300)
		f.tt.Frame()
		if s := f.a.fontScale; s < last || s > last*1.15 {
			t.Fatalf("step %d took the text from %v to %v", i, last, s)
		}
		last = f.a.fontScale
	}
	two.Up(250, 300)
	f.tt.Frame()
	one.Move(110, 420)
	f.tt.Frame()
	one.Up(110, 420)
	f.rest()
	if last < 1.4 || f.a.fontScale != last || p.keys != "" {
		t.Fatalf("the text is at %v then %v, the program got %q", last, f.a.fontScale, p.keys)
	}
}
