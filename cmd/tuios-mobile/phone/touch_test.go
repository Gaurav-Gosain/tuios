package phone

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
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
	f := &fingerRig{p: p, x: 120, y: 300}
	f.a, f.tt = openWith(t, &artBackend{}, onePane("one"), p, 393, 852, 1)
	return f
}

func (f *fingerRig) size() float32 { return f.a.term.scale.Peek() }

func pager(t *testing.T, rows, step int, modes string) (*fingerRig, *pagerPane) {
	t.Helper()
	p := &pagerPane{artPane: artPane{termview.New(40, rows, TermPalette(true), nil)}, top: 5000, step: step, rows: rows}
	_, _ = p.t.Write([]byte("\x1b[?1049h" + modes))
	p.draw()
	return fingerApp(t, p), p
}

func shell(t *testing.T, rows, lines int) *fingerRig {
	t.Helper()
	p := &typedPane{artPane: artPane{termview.New(40, rows, TermPalette(true), nil)}}
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "line %05d\r\n", i)
	}
	_, _ = p.t.Write([]byte(b.String() + "$ "))
	return fingerApp(t, p)
}

func (f *fingerRig) shows(t *testing.T) string {
	t.Helper()
	frames(f.tt)
	ps := &f.a.viewOf(t, onePane("one")).ps
	return frameText(f.p.Term().Frame(), ps.shownFrom, ps.shownTo)
}

func (f *fingerRig) first(t *testing.T) int {
	t.Helper()
	text := f.shows(t)
	_, after, _ := strings.Cut(text, "line ")
	var v int
	if _, err := fmt.Sscanf("line "+after, "line %05d", &v); err != nil {
		t.Fatalf("no line shows: %q", text)
	}
	return v
}

func (f *fingerRig) drag(dx, dy float32, steps int) {
	x, y := f.x, f.y
	for i := 1; i <= steps; i++ {
		f.tt.Advance(16 * time.Millisecond)
		k := float32(i) / float32(steps)
		f.x, f.y = x+dx*k, y+dy*k
		finger{f.tt, 1}.move(f.x, f.y)
	}
}

func (f *fingerRig) down() {
	finger{f.tt, 1}.down(f.x, f.y)
}

func (f *fingerRig) rest() {
	for range 20 {
		f.tt.Advance(16 * time.Millisecond)
		f.tt.Frame()
	}
}

func (f *fingerRig) up() {
	finger{f.tt, 1}.up(f.x, f.y)
}

func (f *fingerRig) cell() float32 { return termSize * termLine * f.size() }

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

// TestTheWheelStops: a program that does not move for the wheel, as one at the
// end of its text, gets no wheel after the drag, and none back.
func TestTheWheelStops(t *testing.T) {
	for _, far := range []float32{60, 107, 198} {
		for _, steps := range []int{60, 5} {
			for _, way := range []float32{1, -1} {
				t.Run(fmt.Sprintf("%v in %d frames %v", far, steps, way), func(t *testing.T) {
					f, p := pager(t, 20, 0, mouseModes)
					f.down()
					f.drag(0, way*far, steps)
					f.up()
					for range 8 {
						f.rest()
					}
					with, back := "\x1b[<64;", "\x1b[<65;"
					if way < 0 {
						with, back = back, with
					}
					if strings.Count(p.keys, with) == 0 || strings.Contains(p.keys, back) {
						t.Errorf("the drag sent %q", p.keys)
					}
					p.keys = ""
					for range 16 {
						f.rest()
					}
					if p.keys != "" {
						t.Errorf("2.5 s after the drag the app still sends %q", p.keys)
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
	f.x, f.y = 300, 450
	f.down()
	f.drag(0, 120, 20)
	f.rest()
	f.up()
	if f.p.Term().SelectedText() != text || f.first(t) >= before-3 {
		t.Fatalf("a drag after it chose %q for %q and showed line %d, not over %d", f.p.Term().SelectedText(), text, f.first(t), before-3)
	}
}

// TestADragAsksForEachFrame: while a finger moves, each frame of the pane asks
// for the next one. A finger that rests asks for none.
func TestADragAsksForEachFrame(t *testing.T) {
	f := shell(t, 20, 500)
	f.down()
	for i := range 8 {
		f.drag(0, 12, 1)
		f.tt.Frame()
		if !f.tt.FrameRequested() {
			t.Fatalf("after move %d no frame is asked for", i)
		}
	}
	f.rest()
	if f.tt.FrameRequested() {
		t.Fatal("a finger that rests still asks for frames")
	}
	f.up()
}

// TestLatestShowsWithAHiddenSelection: chosen text that scrolled away does not
// hide the way back to the end.
func TestLatestShowsWithAHiddenSelection(t *testing.T) {
	f := shell(t, 20, 500)
	f.x = 40
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	f.x = 340
	for range 4 {
		f.y = 380
		f.down()
		f.drag(0, 220, 12)
		f.rest()
		f.up()
	}
	frames(f.tt)
	if !f.p.Term().HasSelection() || !f.tt.HasText("Latest") {
		t.Fatalf("selection %v, the screen shows %q", f.p.Term().HasSelection(), f.tt.Texts())
	}
}

type roomsBackend struct {
	artBackend
}

func (b *roomsBackend) Snapshot() Snapshot {
	return Snapshot{Machines: []Machine{{Name: "m", State: appui.State{Up: true, Opened: 1, Read: 1, Sessions: []dc.SessionRow{{Name: "s"}, {Name: "z"}}}}}}
}

func (b *roomsBackend) Windows(string, string) ([]dc.WindowRow, error) {
	return []dc.WindowRow{{ID: "one", Title: "one"}, {ID: "two", Title: "two"}, {ID: "three", Title: "three"}}, nil
}

func (b *roomsBackend) OpenPane(string, string, string, func()) Pane {
	return &typedPane{artPane: artPane{termview.New(40, 12, termview.Palette{}, nil)}}
}

// TestSideSwipe: a long, quick and flat swipe goes to the next pane, and one
// of two fingers to the next session. A slow, short or slanted one stays.
func TestSideSwipe(t *testing.T) {
	for _, c := range []struct {
		name         string
		down, dx, dy float32
		steps, hands int
		want         string
	}{
		{"quick", 0, -180, 6, 8, 1, "s two"},
		{"quick back", 0, 180, 6, 8, 1, "s three"},
		{"slow", 0, -180, 6, 80, 1, "s one"},
		{"short", 0, -70, 0, 5, 1, "s one"},
		{"slanted", 0, -150, 110, 8, 1, "s one"},
		{"scroll then side", 30, -160, 0, 8, 1, "s one"},
		{"two fingers", 0, -180, 6, 8, 2, "z one"},
	} {
		t.Run(c.name, WithWorkers(func(t *testing.T) {
			a, tt := openWith(t, &roomsBackend{}, onePane("one"), nil, 393, 852, 1)
			synctest.Wait()
			st := a.stageOf(onePane("one"))
			Until(t, tt, "the panes before the swipe", func() bool { return st.loaded })
			frames(tt)
			f := &fingerRig{a: a, tt: tt, x: 290, y: 300}
			if c.dx > 0 {
				f.x = 80
			}
			other := finger{tt, 2}
			f.down()
			if c.hands == 2 {
				other.down(f.x+40, f.y)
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
					other.move(f.x+40, f.y)
				}
				finger{tt, 1}.move(f.x, f.y)
			}
			if c.hands == 2 {
				other.up(f.x+40, f.y)
			}
			f.up()
			var got string
			for range 200 {
				synctest.Wait()
				frames(tt)
				top, _ := a.peekTop()
				st := a.stageOf(top)
				if got = top.Session + " " + a.paneIn(st, a.panes(st)); got == c.want {
					break
				}
			}
			if got != c.want {
				t.Fatalf("the swipe shows %q, want %q", got, c.want)
			}
		}))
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
	f.down()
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
			func() { press(t, f.tt, "Go to the end") },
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
			if words := strconv.Itoa(before-f.first(t)) + " lines"; !f.tt.HasText(words) {
				t.Fatalf("%d rows: %q does not show: %q", rows, words, f.tt.Texts())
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
	one, two := finger{f.tt, 1}, finger{f.tt, 2}
	one.down(100, 300)
	two.down(180, 310)
	f.tt.Frame()
	for i := 1; i <= 20; i++ {
		f.tt.Advance(16 * time.Millisecond)
		one.move(100, 300+float32(i)*9)
		two.move(180, 310+float32(i)*9)
		f.tt.Frame()
	}
	f.rest()
	two.up(180, 490)
	one.up(100, 480)
	f.rest()
	if got := before - f.first(t); got < 8 || got > 11 || f.size() != 1 {
		t.Fatalf("a drag of 10 rows with two fingers moved %d, text at %v", got, f.size())
	}
}

// TestPinchSizesText: the text grows with the fingers and nothing scrolls,
// also when one finger lifts before the other.
func TestPinchSizesText(t *testing.T) {
	f, p := pager(t, 20, 3, mouseModes)
	ticks, sizes := 0, 0
	f.a.Hooks.Feel = func(Feel) { ticks++ }
	one, two := finger{f.tt, 1}, finger{f.tt, 2}
	one.down(150, 300)
	f.tt.Frame()
	two.down(210, 300)
	f.tt.Frame()
	last := f.size()
	for i := 1; i <= 20; i++ {
		f.tt.Advance(16 * time.Millisecond)
		one.move(150-float32(i)*2, 300)
		two.move(210+float32(i)*2, 300)
		f.tt.Frame()
		if s := f.size(); s < last || s > last*1.15 {
			t.Fatalf("step %d took the text from %v to %v", i, last, s)
		}
		if f.size() != last {
			sizes++
		}
		last = f.size()
	}
	if ticks == 0 || ticks > sizes {
		t.Fatalf("%d ticks for %d sizes", ticks, sizes)
	}
	two.up(250, 300)
	f.tt.Frame()
	one.move(110, 420)
	f.tt.Frame()
	one.up(110, 420)
	f.rest()
	if last < 1.4 || f.size() != last || p.keys != "" {
		t.Fatalf("the text is at %v then %v, the program got %q", last, f.size(), p.keys)
	}
}
