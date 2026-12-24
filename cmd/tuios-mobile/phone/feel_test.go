package phone_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const frame = 16 * time.Millisecond

// starts returns the first thing on the screen whose name starts with name.
func (r *rig) starts(name string) ui.AccessInfo {
	r.t.Helper()
	for _, i := range r.AccessAll() {
		if strings.HasPrefix(i.Name, name) && !i.Offscreen && i.Bounds.W > 0 {
			return i
		}
	}
	r.t.Fatalf("nothing starts with %q: %q", name, r.Texts())
	return ui.AccessInfo{}
}

func mid(b ui.Rect) ui.Point { return ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2} }

func (r *rig) hold(p ui.Point) {
	r.FingerDown(p)
	r.Advance(700 * time.Millisecond)
	r.FingerUp(p)
	r.settle()
}

func (r *rig) drag(from, to ui.Point, steps int) {
	r.FingerDown(from)
	for i := 1; i <= steps; i++ {
		k := float32(i) / float32(steps)
		r.FingerMove(ui.Point{X: from.X + (to.X-from.X)*k, Y: from.Y + (to.Y-from.Y)*k})
	}
}

// sleeping makes every agent idle, so nothing on the screen has a reason to
// move.
func sleeping(b *phonetest.Backend) {
	for i := range b.Machines {
		m := &b.Machines[i]
		m.State.Items, m.State.Inbox = nil, appui.Inbox{}
		m.State.Agents = slices.Clone(m.State.Agents)
		for j := range m.State.Agents {
			m.State.Agents[j].State = dc.AgentIdle
		}
	}
}

// TestAQuickTapShows: a tap that lifts at once still moves what it touches, and
// afterwards the app is still.
func TestAQuickTapShows(t *testing.T) {
	r := open(t, aPhone, sleeping)
	tab := func() ui.Rect {
		for _, i := range r.AccessAll() {
			if i.Role == ui.RoleTab && i.Name == "Projects" {
				return i.Bounds
			}
		}
		return ui.Rect{}
	}
	b := tab()
	r.FingerDown(mid(b))
	r.FingerUp(mid(b))
	least := b.W
	for range 6 {
		r.Advance(frame)
		least = min(least, tab().W)
	}
	if least > b.W-3 {
		t.Errorf("the button went from %v to %v", b.W, least)
	}
	r.settle()
	if r.Animating() || r.FrameRequested() {
		t.Error("the app still draws")
	}
}

// TestADragOffAButtonLetsItGo: the button comes back, and does nothing.
func TestADragOffAButtonLetsItGo(t *testing.T) {
	r := open(t, aPhone, sleeping)
	b := r.starts("More").Bounds
	r.FingerDown(mid(b))
	r.Advance(200 * time.Millisecond)
	if w := r.starts("More").Bounds.W; w > b.W-3 {
		t.Errorf("held, the tab is %v wide, and was %v", w, b.W)
	}
	r.FingerMove(ui.Point{X: 200, Y: 300})
	r.FingerUp(ui.Point{X: 200, Y: 300})
	r.settle()
	if w := r.starts("More").Bounds.W; w != b.W {
		t.Errorf("let go, the tab is %v wide, and was %v", w, b.W)
	}
	r.hides("Settings")
}

func TestLongPressOnAnAgent(t *testing.T) {
	r := open(t, aPhone, sleeping)
	row := r.starts("dark-mode, ")
	r.hold(mid(row.Bounds))
	r.sees("Open the terminal")
	if got := r.Haptics(); !slices.Equal(got, []string{"medium"}) {
		t.Errorf("haptics %q", got)
	}
	if !r.back() {
		t.Fatal("Back did not take the menu")
	}
	r.hides("Open the terminal")
	r.hold(mid(row.Bounds))
	r.tap("Open the conversation")
	r.hides("Open the terminal")
	if _, ok := r.AccessNamed("Back"); !ok {
		t.Errorf("no page opened: %q", r.Texts())
	}
}

func TestSwipeOnAnAgent(t *testing.T) {
	var felt []phone.Feel
	r := openWith(t, aPhone, phone.Hooks{Feel: func(f phone.Feel) { felt = append(felt, f) }}, sleeping)
	b := r.starts("dark-mode, ").Bounds
	at := func(x float32) ui.Point { return ui.Point{X: x, Y: b.Y + b.H/2} }
	r.drag(at(330), at(230), 8)
	r.Advance(200 * time.Millisecond)
	r.FingerUp(at(230))
	r.settle()
	r.sees("Message")
	r.sees("Terminal")
	if len(felt) != 0 {
		t.Errorf("a short swipe ticks: %v", felt)
	}
	r.FingerDown(at(100))
	r.FingerUp(at(100))
	r.settle()
	r.hides("Message")
	if _, ok := r.AccessNamed("Back"); ok {
		t.Fatal("the tap that closes the row opened it too")
	}
	r.drag(at(370), at(60), 12)
	r.Advance(200 * time.Millisecond)
	if !slices.Equal(felt, []phone.Feel{phone.FeelStep}) {
		t.Errorf("a full swipe ticks %v", felt)
	}
	r.FingerUp(at(60))
	r.settle()
	if _, ok := r.AccessNamed("Back"); !ok {
		t.Errorf("a full swipe opened nothing: %q", r.Texts())
	}
}

// TestRowsStayWhereTheyAreAsWordsChange: an agent that says something new does
// not make its row come in again.
func TestRowsStayWhereTheyAreAsWordsChange(t *testing.T) {
	r := open(t, aPhone)
	was := r.starts("billing-split, ").Bounds
	m := &r.b.Machines[0].State
	m.Agents = slices.Clone(m.Agents)
	for i := range m.Agents {
		m.Agents[i].Message += " now"
	}
	r.a.Redraw()
	for range 10 {
		r.Advance(frame)
		if b := r.starts("billing-split, ").Bounds; b.H < was.H-1 {
			t.Fatalf("the row went from %v to %v", was, b)
		}
	}
}

// TestHapticsCanBeOff follows the setting.
func TestHapticsCanBeOff(t *testing.T) {
	for _, off := range []bool{false, true} {
		n := 0
		r := openSet(t, aPhone, phone.Hooks{Feel: func(phone.Feel) { n++ }}, phone.Settings{NoHaptics: off})
		r.tap("More")
		if want := map[bool]int{false: 1, true: 0}[off]; n != want {
			t.Errorf("off %v: %d ticks for a tab, not %d", off, n, want)
		}
	}
}

// TestMovesCostLittle: an app with nothing to show draws nothing, and a move
// paints and measures only what it moves.
func TestMovesCostLittle(t *testing.T) {
	r := open(t, aPhone, sleeping)
	for range 60 {
		r.Advance(frame)
	}
	spent := func(what string, do func()) ui.Stats {
		was := r.Stats()
		do()
		now := r.Stats()
		d := ui.Stats{Frames: now.Frames - was.Frames, Made: now.Made - was.Made, Measured: now.Measured - was.Measured, Shaped: now.Shaped - was.Shaped, Painted: now.Painted - was.Painted, Bindings: now.Bindings - was.Bindings}
		t.Logf("%s: %+v", what, d)
		if d.Made+d.Measured+d.Shaped > 0 {
			t.Errorf("%s makes or measures: %+v", what, d)
		}
		return d
	}
	if r.Animating() || r.FrameRequested() {
		t.Error("the still app asks for frames")
	}
	b := r.starts("More").Bounds
	if d := spent("press", func() {
		r.FingerDown(mid(b))
		for range 6 {
			r.Advance(frame)
		}
	}); d.Painted > 20*d.Frames {
		t.Errorf("a press paints %d elements in %d frames", d.Painted, d.Frames)
	}
	r.FingerMove(ui.Point{X: 200, Y: 300})
	r.FingerUp(ui.Point{X: 200, Y: 300})
	r.settle()
	if err := r.Click("New"); err != nil {
		t.Fatal(err)
	}
	r.Advance(3 * frame)
	spent("sheet", func() {
		for range 6 {
			r.Advance(frame)
		}
	})
	r.settle()
	r.drag(ui.Point{X: 200, Y: 215}, ui.Point{X: 200, Y: 260}, 4)
	spent("finger on a sheet", func() {
		for i := range 6 {
			r.FingerMove(ui.Point{X: 200, Y: 260 + float32(i)*6})
		}
	})
}

// TestARowBecomesTheHead: the icon and the name of a row go to the head of the
// page, stand there after the move, and the row has them again on the way back.
func TestARowBecomesTheHead(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		for i := range b.Machines {
			m := &b.Machines[i].State
			m.Items, m.Inbox = nil, appui.Inbox{Working: m.Inbox.Working}
		}
	})
	row := r.starts("docs-sync, ").Bounds
	heading := func() ui.Rect {
		for _, i := range r.AccessAll() {
			if i.Role == ui.RoleHeading && i.Name == "docs-sync" {
				return i.Bounds
			}
		}
		return ui.Rect{}
	}
	r.FingerDown(mid(row))
	r.FingerUp(mid(row))
	r.Advance(frame)
	if h := heading(); h.Y < row.Y-row.H || h.X > row.X+row.W/2 {
		t.Errorf("the name starts at %v, away from its row at %v", h, row)
	}
	r.settle()
	if h := heading(); h.Y > row.Y-row.H || h.W == 0 {
		t.Errorf("the name rests at %v, not in the head", h)
	}
	if err := r.Click("Back"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if b := r.starts("docs-sync, ").Bounds; b != row {
		t.Errorf("the row came back at %v, not %v", b, row)
	}
}
