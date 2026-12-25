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

// TestASwipedRowClosesAsThePageGoes: a row that is open is closed when the
// person comes back from another tab.
func TestASwipedRowClosesAsThePageGoes(t *testing.T) {
	for _, d := range devices {
		r := open(t, d, sleeping)
		row := r.starts("dark-mode, ").Bounds
		from, to := ui.Point{X: row.X + row.W - 20, Y: row.Y + row.H/2}, ui.Point{X: row.X + row.W - 130, Y: row.Y + row.H/2}
		r.drag(from, to, 8)
		r.Advance(200 * time.Millisecond)
		r.FingerUp(to)
		r.settle()
		r.sees("Message")
		r.tap("Projects")
		r.tap("Home")
		r.hides("Message")
		if now := r.starts("dark-mode, ").Bounds; now != row {
			t.Errorf("%s: the row came back at %v, not %v", d.name, now, row)
		}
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
	row := mid(r.starts("dark-mode, ").Bounds)
	r.drag(ui.Point{X: 330, Y: row.Y}, ui.Point{X: 290, Y: row.Y}, 4)
	r.Advance(3 * frame)
	spent("finger on a row", func() {
		for i := range 10 {
			r.FingerMove(ui.Point{X: 290 - float32(i)*8, Y: row.Y})
			r.Advance(frame)
		}
	})
	r.FingerMove(ui.Point{X: 330, Y: row.Y})
	r.FingerUp(ui.Point{X: 330, Y: row.Y})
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

// TestADialogCanBePulledAway: on a tablet a sheet stands in the middle, and
// goes down with the finger all the same. A short pull springs back.
func TestADialogCanBePulledAway(t *testing.T) {
	for _, from := range []string{"New agent", "Work on a copy"} {
		r := open(t, aTablet)
		r.tap("New")
		x, ok := r.Find(from)
		if !ok {
			t.Fatalf("no %s: %q", from, r.Texts())
		}
		p := mid(x)
		r.drag(p, ui.Point{X: p.X, Y: p.Y + 40}, 6)
		if now, _ := r.Find(from); now.Y < x.Y+25 {
			t.Errorf("%s: 40 of the finger moved the dialog %v", from, now.Y-x.Y)
		}
		r.Advance(200 * time.Millisecond)
		r.FingerUp(ui.Point{X: p.X, Y: p.Y + 40})
		r.settle()
		if now, ok := r.Find(from); !ok || now != x {
			t.Fatalf("%s: a short pull left the dialog at %v, not %v", from, now, x)
		}
		r.drag(p, ui.Point{X: p.X, Y: p.Y + 260}, 8)
		r.FingerUp(ui.Point{X: p.X, Y: p.Y + 260})
		r.settle()
		if r.named(newField) {
			t.Errorf("%s: the dialog stays after a long pull", from)
		}
	}
}

// TestAQuestionWaitsForItsPane: while the panes are on their way no question
// shows, and it comes as a card with its pane.
func TestAQuestionWaitsForItsPane(t *testing.T) {
	for _, d := range devices {
		held := make(chan struct{})
		r := open(t, d, func(b *phonetest.Backend) { b.OnRead = func(string) { <-held } })
		r.a.SetTab(phone.TabTerminal)
		r.settle()
		r.sees("Loading the panes")
		for _, s := range r.Texts() {
			if strings.Contains(s, "needs you") || strings.Contains(s, "Run this command?") {
				t.Errorf("%s: %q shows before the panes", d.name, s)
			}
		}
		close(held)
		r.until("the question does not show", func() bool { return r.onScreen("Allow once") })
	}
}

// TestATabChangeIsNeverEmpty: the page before stays until the next one is over
// it, so no picture of the change shows bare ground, and each tab keeps its
// icon.
func TestATabChangeIsNeverEmpty(t *testing.T) {
	for _, d := range devices {
		r := open(t, d)
		r.a.SetTab(phone.TabTerminal)
		r.settle()
		r.until("the panes do not show", func() bool { return r.onScreen("Allow once") })
		r.a.SetTab(phone.TabHome)
		r.settle()
		ink := func(b ui.Rect) int {
			img := r.Image()
			k := float32(img.Rect.Dx()) / d.w
			ground, n := img.RGBAAt(int((b.X+1)*k), int((b.Y+1)*k)), 0
			for y := b.Y; y < b.Y+b.H; y++ {
				for x := b.X; x < b.X+b.W; x++ {
					if c := img.RGBAAt(int(x*k), int(y*k)); max(c.R, ground.R)-min(c.R, ground.R) > 24 || max(c.B, ground.B)-min(c.B, ground.B) > 24 {
						n++
					}
				}
			}
			return n
		}
		page := ui.Rect{X: 10, Y: 66, W: 380, H: 660}
		if d == aTablet {
			page = ui.Rect{X: 100, Y: 40, W: 1200, H: 900}
		}
		for _, name := range []string{"Projects", "More", "Terminal", "Home"} {
			was := ink(page)
			if was < 5000 {
				t.Fatalf("%s: the page before %s shows nothing", d.name, name)
			}
			tab, _ := r.AccessByRole(ui.RoleTab, name)
			b := tab.Bounds
			if b.W == 0 {
				continue
			}
			icon := ui.Rect{X: b.X + b.W/2 - 13, Y: b.Y + 6, W: 26, H: b.H/2 - 4}
			r.FingerDown(mid(b))
			r.FingerUp(mid(b))
			var inks, icons []int
			for range 10 {
				r.Advance(frame)
				inks, icons = append(inks, ink(page)), append(icons, ink(icon))
			}
			r.settle()
			least := min(was, ink(page)) / 4
			_, stays := r.AccessByRole(ui.RoleTab, name)
			for i := range inks {
				if inks[i] < least || stays && icons[i] < 10 {
					t.Errorf("%s, %s: picture %d is empty: %v of %d, icon %v", d.name, name, i, inks, least, icons)
					break
				}
			}
		}
	}
}

// TestTheCheckDrawsOnce: the dot of an agent that finishes moves for a moment,
// and the app is still after it.
func TestTheCheckDrawsOnce(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		sleeping(b)
		b.Machines[0].State.Agents[2].State = dc.AgentWorking
	})
	r.b.Machines[0].State.Agents = slices.Clone(r.b.Machines[0].State.Agents)
	r.b.Machines[0].State.Agents[2].State = dc.AgentIdle
	r.a.Redraw()
	r.Advance(800 * time.Millisecond)
	if !r.FrameRequested() && !r.Animating() {
		t.Error("the check does not draw")
	}
	r.Advance(700 * time.Millisecond)
	r.settle()
	if r.FrameRequested() || r.Animating() {
		t.Error("the check does not end")
	}
	r.a.Redraw()
	r.Advance(300 * time.Millisecond)
	if r.FrameRequested() || r.Animating() {
		t.Error("the check draws again")
	}
}

// TestASkeletonWaitsAMoment: a conversation that comes at once shows no sign of
// waiting, and a slow one shows its skeleton until it is there.
func TestASkeletonWaitsAMoment(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) { b.Hold = make(chan struct{}) })
	waits := func() bool { _, on := r.AccessNamed("Loading the conversation"); return on }
	b := mid(r.starts("billing-split, ").Bounds)
	r.FingerDown(b)
	r.FingerUp(b)
	r.Advance(100 * time.Millisecond)
	if waits() {
		t.Error("the skeleton shows at once")
	}
	r.Advance(300 * time.Millisecond)
	if !waits() {
		t.Error("a slow conversation shows no skeleton")
	}
	close(r.b.Hold)
	r.until("the skeleton goes", func() bool { return !waits() })
}
