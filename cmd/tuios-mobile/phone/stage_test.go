package phone_test

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type asked struct{ got chan map[string]any }

func ask(b *phonetest.Backend, verb string, answer map[string]any, then ...func()) asked {
	a := asked{make(chan map[string]any, 8)}
	if b.On == nil {
		b.On = map[string]func(string, map[string]any) (any, error){}
	}
	b.On[verb] = func(_ string, params map[string]any) (any, error) {
		for _, fn := range then {
			b.Change(fn)
		}
		a.got <- maps.Clone(params)
		return answer, nil
	}
	return a
}

func (a asked) next(r *rig) map[string]any {
	r.t.Helper()
	r.until("the app did not ask the machine", func() bool { return len(a.got) > 0 })
	return <-a.got
}

func (a asked) none(t *testing.T) {
	t.Helper()
	select {
	case p := <-a.got:
		t.Fatalf("the app asked the machine for %v", p)
	default:
	}
}

func terminal(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
	t.Helper()
	r := open(t, d, prep...)
	r.a.LoadPage(r.Tester, func() {
		r.a.SetTab(phone.TabTerminal)
		r.settle()
	})
	r.until("the session does not load", func() bool {
		_, on := r.AccessNamed("Loading the panes")
		return !on
	})
	r.settle()
	return r
}

func (r *rig) onScreen(name string) bool {
	i, ok := r.AccessNamed(name)
	return ok && !i.Offscreen && i.Bounds.W > 0
}

func (r *rig) box(name string) ui.Rect {
	r.t.Helper()
	i, ok := r.AccessNamed(name)
	if !ok {
		r.t.Fatalf("no %q in %q", name, r.Texts())
	}
	return i.Bounds
}

func middle(b ui.Rect) ui.Point { return ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2} }

func (r *rig) pull(from, to ui.Point) {
	r.FingerDown(from)
	for i := range 8 {
		k := float32(i+1) / 8
		r.FingerMove(ui.Point{X: from.X + (to.X-from.X)*k, Y: from.Y + (to.Y-from.Y)*k})
	}
}

func (r *rig) reach(name, first string) {
	r.t.Helper()
	at := middle(r.box(first))
	for range 40 {
		if b := r.box(name); b.W > 60 {
			break
		}
		to := ui.Point{X: at.X - 40, Y: at.Y}
		r.pull(at, to)
		r.FingerUp(to)
		r.settle()
	}
	r.tap(name)
}

func five(b *phonetest.Backend) {
	for i := range 5 {
		n := strconv.Itoa(i + 1)
		b.Panes = append(b.Panes, dc.WindowRow{ID: "p" + n, DisplayName: "job " + n, Workspace: 1 + i/3})
	}
	b.Tree = &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "p1"}, B: &phone.Tree{Ratio: 0.5, A: &phone.Tree{Pane: "p2"}, B: &phone.Tree{Pane: "p3"}}}
}

func TestTerminalShowsThePanes(t *testing.T) {
	r := terminal(t, aTablet)
	for _, want := range []string{"web", "devbox", "auth-refresh", "shell"} {
		r.sees(want)
	}
	left, right := r.box("Terminal auth-refresh"), r.box("Terminal shell")
	if left.X+left.W > right.X || right.H < 700 || left.H < 300 {
		t.Errorf("the panes are at %v and %v", left, right)
	}
	r.tap("Enlarge auth-refresh")
	if r.onScreen("Terminal shell") || r.box("Terminal auth-refresh").W < 1200 {
		t.Error("Enlarge does not give the pane the whole page")
	}
	r.back()
	if !r.onScreen("Terminal shell") {
		t.Error("Back does not bring the other pane again")
	}
	r.tap("Terminal shell")
	r.tap("Enlarge shell")
	if !r.onScreen("Terminal shell") || r.onScreen("Terminal auth-refresh") {
		t.Error("Enlarge does not take the pane in use")
	}
}

// TestTerminalOfAPhone: one pane takes the screen, a tab leads to each other
// one, and Back leads to Home.
func TestTerminalOfAPhone(t *testing.T) {
	r := terminal(t, aPhone, five)
	if r.onScreen("Projects") {
		t.Error("the tabs of the app show")
	}
	for i := range 5 {
		name := "job " + strconv.Itoa(i+1)
		r.reach(name, "job "+strconv.Itoa(max(1, i)))
		if !r.onScreen("Terminal "+name) || !r.onScreen("Close "+name) {
			t.Errorf("%s is not on the screen", name)
		}
	}
	r.back()
	r.sees("2 need you")
}

// TestOnePaneHasItsMenu: with large text, a phone on its side has room for one
// pane. The menus of the pane and of the project are both there.
func TestOnePaneHasItsMenu(t *testing.T) {
	r := terminal(t, device{name: "side", w: 852, h: 393})
	r.SetPreferences(ui.Preferences{TextScale: 1.8})
	r.settle()
	r.tap("Pane menu")
	r.sees("Close the pane")
	r.tap("Close")
	r.tap("Other terminals, web")
	r.sees("End the project")
}

func TestTerminalGoesToAnotherSession(t *testing.T) {
	hooks := kept()
	r := openWith(t, aTablet, hooks)
	r.a.SetTab(phone.TabTerminal)
	r.settle()
	r.tap("Other terminals, web")
	r.tap("tuios")
	r.sees("laptop")
	if !r.onScreen("Other terminals, tuios") {
		t.Fatalf("the session is not on the screen: %q", r.Texts())
	}
	r = openWith(t, aTablet, hooks)
	r.a.SetTab(phone.TabTerminal)
	r.settle()
	if !r.onScreen("Other terminals, tuios") {
		t.Error("the app forgets the session")
	}
}

// TestLongTerminalsMenuShowsWhereYouAre: with more projects than the menu can
// show, the one on the screen is still in view, with its check. A phone has the
// others on a page of the sheet.
func TestLongTerminalsMenuShowsWhereYouAre(t *testing.T) {
	for _, d := range []device{aPhone, aTablet} {
		r := terminal(t, d, func(b *phonetest.Backend) {
			st := &b.Machines[0].State
			for i := range 40 {
				st.Sessions = slices.Insert(st.Sessions, 0, dc.SessionRow{Name: "more-" + strconv.Itoa(i), ID: "more-" + strconv.Itoa(i)})
			}
		})
		r.a.OpenSession("devbox", "web")
		r.settle()
		r.tap("Other terminals, web")
		name := "web"
		if d.name == aPhone.name {
			r.tap("Other terminals")
			name = "web, devbox"
		}
		r.until("the selected project in the menu on "+d.name, func() bool {
			for _, it := range r.AccessAll() {
				if it.Name == name && (it.Checked || it.Selected) {
					return !it.Offscreen && it.Bounds.Y+it.Bounds.H <= d.h
				}
			}
			return false
		})
	}
}

// TestPaneClosesAtOnce: the machine closes the pane at once, the next one takes
// its place, and a new pane can open in the same folder.
func TestPaneClosesAtOnce(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var closed, opened asked
			r := terminal(t, d, func(b *phonetest.Backend) {
				b.Panes = []dc.WindowRow{{ID: "p1", DisplayName: "job 1", Cwd: "/srv/job"}, {ID: "p2", DisplayName: "job 2"}}
				closed = ask(b, "close-window", nil)
				opened = ask(b, "new-window", map[string]any{"window_id": "p9"})
			})
			r.tap("Close job 1")
			if p := closed.next(r); p["window"] != "p1" || p["session"] != "web" {
				t.Errorf("the app closed %v", p)
			}
			r.until("no word on the closed pane", func() bool { return r.HasText("Closed job 1.") })
			r.settle()
			if r.onScreen("Terminal job 1") || !r.onScreen("Terminal job 2") {
				t.Fatal("the next pane does not take the place of the closed one")
			}
			r.tap("Open again")
			r.until("the app opens no pane", func() bool { return len(opened.got) > 0 })
			if p := opened.next(r); p["cwd"] != "/srv/job" {
				t.Errorf("the app opened %v", p)
			}
		})
	}
}

// TestCloseAsksWhenWorkStops: a pane with an agent or a program at work closes
// only after an answer.
func TestCloseAsksWhenWorkStops(t *testing.T) {
	for _, c := range []struct{ pane, words string }{
		{"auth-refresh", "auth-refresh waits for your answer. Close it?"},
		{"notes", "vim still runs here. Close it?"},
	} {
		t.Run(c.pane, func(t *testing.T) {
			var closed asked
			r := terminal(t, aTablet, func(b *phonetest.Backend) {
				b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh"}, {ID: "p2", DisplayName: "notes", Foreground: "/usr/bin/vim a.md"}, {ID: "p3", DisplayName: "shell", Foreground: "-zsh"}}
				closed = ask(b, "close-window", nil)
			})
			r.tap("Close " + c.pane)
			r.until("no question", func() bool { return r.HasText(c.words) })
			r.tap("Cancel")
			r.settle()
			closed.none(t)
			if !r.onScreen("Terminal " + c.pane) {
				t.Fatal("the pane went before the answer")
			}
			r.tap("Close " + c.pane)
			r.until("no question", func() bool { return r.HasText(c.words) })
			r.tap("Close pane")
			closed.next(r)
			r.settle()
			if r.onScreen("Terminal "+c.pane) || c.pane == "auth-refresh" && r.HasText("Allow once") {
				t.Fatalf("the pane or its question stays: %q", r.Texts())
			}
		})
	}
}

func TestCloseWithoutTheRight(t *testing.T) {
	r := terminal(t, aPhone, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list") })
	r.tap("Close auth-refresh")
	r.tap("OK")
	if !r.onScreen("Terminal auth-refresh") {
		t.Error("the pane went")
	}
}

// TestMenusOfADeviceThatMayOnlyLook: a menu says at its top that the device may
// only look, leads to the way to allow more, and dims what would not work.
func TestMenusOfADeviceThatMayOnlyLook(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := terminal(t, d, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list") })
			if d.name == aPhone.name {
				r.tap("Other terminals, web")
			} else {
				r.tap("Project menu")
			}
			r.sees("This device may only look")
			for _, name := range []string{"Start an agent", "Rename the project", "End the project"} {
				if n, ok := r.AccessNamed(name); !ok || !n.Disabled {
					t.Errorf("%s works in the menu", name)
				}
			}
			if n, ok := r.AccessNamed("Files"); !ok || n.Disabled {
				t.Error("Files does not work in the menu")
			}
			r.tap("This device may only look")
			r.sees("OK")
		})
	}
}

// TestTabSaysWhoWaits: the tab of a pane that waits says so in words.
func TestTabSaysWhoWaits(t *testing.T) {
	r := terminal(t, aPhone)
	if !r.onScreen("auth-refresh, needs you") {
		t.Errorf("no tab says who waits: %q", r.Texts())
	}
}

// TestUprightTabletShowsTwoPanes: a tablet that stands up shows the panes of a
// session together.
func TestUprightTabletShowsTwoPanes(t *testing.T) {
	r := terminal(t, device{"upright", 834, 1194, 32, 0, 20, 0})
	for _, name := range []string{"Terminal auth-refresh", "Terminal shell"} {
		if !r.onScreen(name) {
			t.Errorf("%s is not on the screen: %q", name, r.Texts())
		}
	}
}

// TestSessionOfAMachineThatIsAway: a session with no pane known says what
// happened and offers to try again.
func TestSessionOfAMachineThatIsAway(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d, func(b *phonetest.Backend) {
				b.Machines[0] = phonetest.Down(b.Machines[0])
				b.Fail = phonetest.ErrOffline
			})
			r.a.SetTab(phone.TabTerminal)
			r.a.OpenSession("devbox", "web")
			r.settle()
			r.sees("devbox does not answer")
			r.tap("Try again")
			if !r.did("retry") {
				t.Errorf("the app asked %q", r.b.Calls())
			}
		})
	}
}

// TestPaneEndsOnTheMachine: a pane that closed somewhere else gives its place to
// the next one, with a word on it.
func TestPaneEndsOnTheMachine(t *testing.T) {
	r := terminal(t, aPhone)
	r.b.Change(func() {
		m := &r.b.Machines[0]
		m.State.Gone, m.State.Moved = map[string]bool{"w1": true}, map[string]uint64{"web": 9}
		r.b.Panes = []dc.WindowRow{{ID: "w2", DisplayName: "shell"}}
	})
	r.a.Redraw()
	r.settle()
	r.sees("The pane auth-refresh closed.")
	if !r.onScreen("Terminal shell") {
		t.Error("the other pane is not on the screen")
	}
}

// TestScratchHasAName: the workspace of the scratch panes shows as "Scratch"
// and not with its number, and no pane can move there.
func TestScratchHasAName(t *testing.T) {
	r := terminal(t, aTablet, func(b *phonetest.Backend) {
		b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh", Workspace: 1}, {ID: "w2", DisplayName: "shell", Workspace: 1000, Scratch: true}}
	})
	r.sees("Workspace 1")
	r.sees("Scratch")
	r.hides("Workspace 1000")
	r.tap("Menu of auth-refresh")
	r.tap("Move the pane")
	r.hides("Move to Scratch")
}

func TestLastPaneCloses(t *testing.T) {
	r := terminal(t, aPhone, func(b *phonetest.Backend) {
		b.Panes = []dc.WindowRow{{ID: "w2", DisplayName: "shell"}}
		ask(b, "new-window", map[string]any{"window_id": "w9"}, func() { b.Panes = []dc.WindowRow{{ID: "w9"}} })
	})
	r.tap("Pane menu")
	r.tap("Close the pane")
	r.until("the empty page does not show", func() bool { return r.HasText("No terminal is open here") })
	r.tap("Open a terminal")
	r.until("the new pane does not show", func() bool { return r.onScreen("Terminal Shell") })
}

// TestSplitShowsThePaneAtOnce: the new pane takes half of the old one before
// the machine has told the new layout.
func TestSplitShowsThePaneAtOnce(t *testing.T) {
	var split asked
	r := terminal(t, aTablet, func(b *phonetest.Backend) {
		split = ask(b, "split-window", map[string]any{"window_id": "w9", "name": "Terminal w9"}, func() {
			b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh"}, {ID: "w2", DisplayName: "shell"}, {ID: "w9"}}
			b.Tree = &phone.Tree{Row: true, Ratio: 0.58, A: &phone.Tree{Pane: "w1"}, B: &phone.Tree{Ratio: 0.5, A: &phone.Tree{Pane: "w2"}, B: &phone.Tree{Pane: "w9"}}}
		})
	})
	was := r.box("Terminal shell")
	r.tap("Split shell")
	r.tap("Split down")
	if p := split.next(r); p["window"] != "w2" || p["side"] != "down" || p["focus"] != false {
		t.Errorf("the app asked for %v", p)
	}
	r.until("the new pane does not show", func() bool { return len(r.AccessAll()) > 0 && r.box("Terminal shell").H < was.H*0.6 })
}

func handleOf(r *rig, name string) ui.Point {
	b := r.box("Menu of " + name)
	return ui.Point{X: b.X + 60, Y: b.Y + b.H/2}
}

// TestPaneMovesByItsTitle: a drag of the title over the middle of a pane
// changes the two, and near a side goes there. The screen says so before the
// finger lifts.
func TestPaneMovesByItsTitle(t *testing.T) {
	var swap, move asked
	prep := func(b *phonetest.Backend) {
		one, two := &phone.Tree{Pane: "w1"}, &phone.Tree{Pane: "w2"}
		swap = ask(b, "swap-window", nil, func() { b.Tree = &phone.Tree{Row: true, Ratio: 0.58, A: two, B: one} })
		move = ask(b, "move-window", nil, func() { b.Tree = &phone.Tree{Ratio: 0.5, A: two, B: one} })
	}
	r := terminal(t, aTablet, prep)
	to := r.box("Terminal shell")
	r.pull(handleOf(r, "auth-refresh"), middle(to))
	r.sees("Swap with shell")
	r.FingerUp(middle(to))
	if p := swap.next(r); p["window"] != "w1" || p["with"] != "w2" {
		t.Errorf("the app asked for %v", p)
	}
	r.settle()
	if r.box("Terminal shell").X > r.box("Terminal auth-refresh").X {
		t.Error("the panes do not change places at once")
	}

	r = terminal(t, aTablet, prep)
	to = r.box("Terminal shell")
	low := ui.Point{X: to.X + to.W/2, Y: to.Y + to.H - 20}
	r.pull(handleOf(r, "auth-refresh"), low)
	r.sees("Below shell")
	drag, ok := r.AccessNamed("Terminal auth-refresh")
	if b := drag.UnclippedBounds; !ok || b.Y+b.H > to.Y+to.H+1 {
		t.Errorf("the dragged pane extends below the stage: %v beside %v", b, to)
	}
	r.FingerUp(low)
	if p := move.next(r); p["window"] != "w1" || p["beside"] != "w2" || p["side"] != "down" {
		t.Errorf("the app asked for %v", p)
	}
	r.settle()
	if up, down := r.box("Terminal shell"), r.box("Terminal auth-refresh"); up.Y > down.Y || up.W < 1200 {
		t.Errorf("the panes are at %v and %v", up, down)
	}
	swap.none(t)
}

// TestDragWithoutATarget: a drop where the pane is already, and a drag that the
// system takes away, change nothing.
func TestDragWithoutATarget(t *testing.T) {
	var swap asked
	r := terminal(t, aTablet, func(b *phonetest.Backend) { swap = ask(b, "swap-window", nil) })
	from := handleOf(r, "auth-refresh")
	home := middle(r.box("Terminal auth-refresh"))
	r.pull(from, home)
	r.sees("Move it over another pane")
	r.FingerUp(home)
	r.hides("Move it over another pane")
	r.pull(from, middle(r.box("Terminal shell")))
	r.FingerCancel()
	r.settle()
	r.hides("Swap with shell")
	swap.none(t)
}

// TestPaneMovesByTheMenu: the menu does all that a drag does.
func TestPaneMovesByTheMenu(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var move asked
			r := terminal(t, d, func(b *phonetest.Backend) { move = ask(b, "move-window", nil) })
			if d.name == aPhone.name {
				r.tap("Pane menu")
			} else {
				r.tap("Menu of auth-refresh")
			}
			r.tap("Move the pane")
			for _, want := range []string{"Swap with shell", "Below shell", "Move to api"} {
				r.sees(want)
			}
			r.tap("Move to api")
			if p := move.next(r); p["window"] != "w1" || p["to_session"] != "api" {
				t.Errorf("the app asked for %v", p)
			}
			r.until("the app does not say where the pane is", func() bool { return r.HasText("auth-refresh is in api now.") })
		})
	}
}

// TestBorderMoves: the border between two panes goes with the finger, and the
// buttons beside it still work.
func TestBorderMoves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := terminal(t, aTablet, func(b *phonetest.Backend) {
			b.Tree = &phone.Tree{Row: true, Ratio: 0.58, A: &phone.Tree{Pane: "w1"}, B: &phone.Tree{Pane: "w2"}}
		})
		release := func(at ui.Point) {
			t.Helper()
			synctest.Wait()
			before := len(r.called("set-layout"))
			r.FingerUp(at)
			synctest.Wait()
			r.until("the app saves the new size", func() bool { return len(r.called("set-layout")) > before && !r.a.SavingLayout() })
			r.settle()
		}
		left, right := r.box("Terminal auth-refresh"), r.box("Terminal shell")
		for _, off := range []float32{-24, 0} {
			at := ui.Point{X: (left.X+left.W+right.X)/2 + off, Y: left.Y + left.H/2}
			was := r.box("Terminal auth-refresh").W
			r.pull(at, ui.Point{X: at.X - 100, Y: at.Y})
			r.settle()
			if now := r.box("Terminal auth-refresh").W; now > was-90 || now < was-110 {
				t.Errorf("the pane went from %v to %v with a drag of 100", was, now)
			}
			release(ui.Point{X: at.X - 100, Y: at.Y})
			r.pull(ui.Point{X: at.X - 100, Y: at.Y}, at)
			release(at)
		}
		r.tap("Close shell")
		r.until("the pane does not close", func() bool { return r.HasText("Closed shell.") })
	})
}

// TestBorderGoesBack: a finger that the system takes leaves the panes as they
// were.
func TestBorderGoesBack(t *testing.T) {
	r := terminal(t, aTablet)
	left, right := r.box("Terminal auth-refresh"), r.box("Terminal shell")
	at := ui.Point{X: (left.X + left.W + right.X) / 2, Y: left.Y + left.H/2}
	r.pull(at, ui.Point{X: at.X - 100, Y: at.Y})
	r.FingerCancel()
	r.settle()
	if now := r.box("Terminal auth-refresh"); now != left {
		t.Errorf("the pane was %v and is %v", left, now)
	}
	if got := r.called("set-layout"); len(got) > 0 {
		t.Errorf("the app saved %q", got)
	}
}

// TestPanesStayWhenTheMachineGoesAway: the panes stay to read while their
// machine does not answer, with words that say so.
func TestPanesStayWhenTheMachineGoesAway(t *testing.T) {
	for _, d := range devices {
		r := terminal(t, d)
		r.b.Change(func() {
			r.b.Machines[0], r.b.Fail = phonetest.Down(r.b.Machines[0]), phonetest.ErrOffline
			r.b.PaneErr = phone.Offline
		})
		r.a.Redraw()
		r.settle()
		if !r.onScreen("Terminal auth-refresh") {
			t.Errorf("%s: the pane is gone: %q", d.name, r.Texts())
		}
		if !r.HasText(phone.Offline+" Retrying.") && !r.HasText("devbox is not connected. You can answer when it connects again.") {
			t.Errorf("%s: no words say that the machine is away: %q", d.name, r.Texts())
		}
	}
}

func TestWorkspaces(t *testing.T) {
	r := terminal(t, aTablet, five)
	r.sees("job 3")
	r.hides("job 4")
	r.tap("Workspace 2")
	r.hides("job 3")
	r.sees("job 4")
	r.sees("job 5")
	r.tap("Terminal job 5")
	r.tap("Workspace 1")
	r.sees("job 1")
}

// TestNamesOfWorkspaces: a workspace with a name shows it, and one without its
// number.
func TestNamesOfWorkspaces(t *testing.T) {
	r := terminal(t, aTablet, five, func(b *phonetest.Backend) {
		ask(b, "session-info", map[string]any{"workspace_names": map[string]string{"2": "logs"}})
	})
	r.sees("Workspace 1")
	r.sees("logs")
	r.hides("Workspace 2")
}

// TestPaneGoesToAWorkspace: a drop on the tab of a workspace moves the pane
// there, and the person stays where they are.
func TestPaneGoesToAWorkspace(t *testing.T) {
	var move asked
	r := terminal(t, aTablet, five, func(b *phonetest.Backend) {
		move = ask(b, "move-window", nil, func() {
			b.Panes = slices.Clone(b.Panes)
			b.Panes[0].Workspace = 2
			b.Tree = &phone.Tree{Ratio: 0.5, A: &phone.Tree{Pane: "p2"}, B: &phone.Tree{Pane: "p3"}}
		})
	})
	tab := middle(r.box("Workspace 2"))
	r.pull(handleOf(r, "job 1"), tab)
	r.sees("Move to Workspace 2")
	r.FingerUp(tab)
	if p := move.next(r); p["window"] != "p1" || p["workspace"] != 2 && p["workspace"] != float64(2) {
		t.Errorf("the app asked for %v", p)
	}
	if !r.onScreen("Terminal job 2") || r.onScreen("Terminal job 1") {
		t.Errorf("the page does not stay: %q", r.Texts())
	}
}

// TestPanesWithoutRoomHaveTabs: a small screen shows what fits, and each other
// pane has a tab.
func TestPanesWithoutRoomHaveTabs(t *testing.T) {
	small := device{"small tablet", 1000, 760, 0, 0, 0, 0}
	r := terminal(t, small, func(b *phonetest.Backend) {
		for i := range 9 {
			b.Panes = append(b.Panes, dc.WindowRow{ID: "p" + strconv.Itoa(i), DisplayName: "job " + strconv.Itoa(i)})
		}
	})
	shown := 0
	var first, hidden string
	for i := range 9 {
		name := "job " + strconv.Itoa(i)
		if b, ok := r.AccessNamed("Terminal " + name); ok {
			if shown++; b.Bounds.W < 290 {
				t.Errorf("%s is %v wide", name, b.Bounds.W)
			}
		} else {
			first, hidden = cmp.Or(first, name), name
		}
	}
	if shown == 0 || shown == 9 {
		t.Fatalf("%d of 9 panes show", shown)
	}
	r.reach(hidden, first)
	if !r.onScreen("Terminal " + hidden) {
		t.Errorf("%s does not come to the screen", hidden)
	}
}

func TestSessionGetsANewName(t *testing.T) {
	r := terminal(t, aTablet, func(b *phonetest.Backend) { b.Machines[0].State.Sessions[0].ID = "s1" })
	r.b.Change(func() {
		st := &r.b.Machines[0].State
		st.Sessions = slices.Clone(st.Sessions)
		st.Sessions[0].Name = "site"
	})
	r.a.Redraw()
	r.settle()
	if !r.onScreen("Other terminals, site") || !r.onScreen("Terminal shell") {
		t.Fatalf("the page does not follow the name: %q", r.Texts())
	}
	r.b.Change(func() {
		st := &r.b.Machines[0].State
		st.Sessions = st.Sessions[1:]
	})
	r.a.Redraw()
	r.settle()
	r.sees("The project site ended.")
	for range 50 {
		r.Advance(100 * time.Millisecond)
	}
	r.hides("The project site ended.")
	if !r.onScreen("Other terminals, api") {
		t.Errorf("no other session shows: %q", r.Texts())
	}
}

func TestTerminalWithoutAMachineThatAnswers(t *testing.T) {
	r := terminal(t, aPhone, func(b *phonetest.Backend) {
		for i := range b.Machines {
			b.Machines[i] = phonetest.Down(b.Machines[i])
		}
		b.Fail = phonetest.ErrOffline
	})
	if !slices.ContainsFunc(r.Texts(), func(s string) bool { return strings.Contains(s, "not answer") }) {
		t.Errorf("the page does not say what is wrong: %q", r.Texts())
	}
	r = terminal(t, aPhone, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].State = appui.State{Up: true}
	})
	r.sees("No terminal is open")
	r.tap("New terminal")
	r.sees("New project on devbox")
}

// TestRowOfPanesFollowsTheFinger pulls the row of tabs to the panes that are
// past the edge of a phone.
func TestRowOfPanesFollowsTheFinger(t *testing.T) {
	r := terminal(t, aPhone, func(b *phonetest.Backend) {
		for i := range 12 {
			b.Panes = append(b.Panes, dc.WindowRow{ID: "p" + strconv.Itoa(i), DisplayName: "job " + strconv.Itoa(i)})
		}
	})
	for range 12 {
		if r.onScreen("job 11") {
			return
		}
		was := r.starts("job ").Bounds
		y := was.Y + was.H/2
		r.drag(ui.Point{X: 330, Y: y}, ui.Point{X: 80, Y: y}, 12)
		r.FingerUp(ui.Point{X: 80, Y: y})
		r.settle()
	}
	t.Errorf("the row does not come to the last pane: %q", r.Texts())
}
