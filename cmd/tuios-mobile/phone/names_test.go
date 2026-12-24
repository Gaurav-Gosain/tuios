//go:build mygo0

package phone

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestPaneNames: a pane without a name of its own is called by its program, or
// by its folder. Two alike get a number, and no id shows.
func TestPaneNames(t *testing.T) {
	id := func(n string) string { return n + "acbd6aa-1111" }
	b := &emptyBackend{ws: []dc.WindowRow{
		{ID: id("1"), Title: "Terminal 1acbd6aa", DisplayName: "Terminal 1acbd6aa", Foreground: "/usr/bin/vim notes/a.md", Cwd: "/home/me/src"},
		{ID: id("2"), Title: "Terminal 2acbd6aa", Foreground: "-zsh", Cwd: "/home/me/src/"},
		{ID: id("3"), Foreground: "fish", Cwd: "/home/me/src"},
		{ID: id("4"), Cwd: "/home/me"},
		{ID: id("5"), Cwd: "/"},
		{ID: id("6")},
		{ID: id("7"), DisplayName: "api"},
		{ID: id("8"), Title: "api"},
		{ID: id("9"), Foreground: "api"},
	}}
	ws, _ := New(b, Hooks{}, Settings{}).windowsOf("m", "s")
	for i, want := range []string{"vim", "src", "src 2", "~", "/", "Shell", "api", "api", "api 3"} {
		if got := windowTitle(ws[i]); got != want {
			t.Errorf("pane %d is called %q, want %q", i+1, got, want)
		}
	}
	if b.ws[0].DisplayName != "Terminal 1acbd6aa" {
		t.Error("the names changed the rows of the backend")
	}
}

// TestNoIDOnTheScreen: neither the list of panes nor the title of a pane shows
// the name that tuios makes from an id.
func TestNoIDOnTheScreen(t *testing.T) {
	for _, w := range []int{393, 1280} {
		r := emptySession(t, w, 852, []string{"open", "write"},
			dc.WindowRow{ID: "9acbd6aa-1", Title: "Terminal 9acbd6aa", Cwd: "/home/me/web", Workspace: 1},
			dc.WindowRow{ID: "8acbd6aa-1", Title: "Terminal 8acbd6aa", Cwd: "/home/me/web", Workspace: 1})
		r.wait("the panes have no names", func() bool { return r.tt.HasText("web 2") })
		if all := strings.Join(r.tt.Texts(), "\n"); strings.Contains(all, "acbd6aa") {
			t.Errorf("%d points wide, the screen shows an id: %q", w, all)
		}
	}
}

// TestOnlyPaneOpensAtOnce: on a phone a tap on a session with one pane shows
// the pane. Back shows the session, and stays there.
func TestOnlyPaneOpensAtOnce(t *testing.T) {
	r := emptySession(t, 393, 852, []string{"open", "write"}, dc.WindowRow{ID: "w1", Title: "one"})
	r.a.SetTab(TabSessions)
	r.pass(time.Second)
	click(t, r.tt, "web")
	r.wait("the pane does not open", func() bool { return r.a.top() != nil && r.a.top().Kind == routePane })
	r.tt.Back()
	r.pass(time.Second)
	if top := r.a.top(); top == nil || top.Kind != routeSession {
		t.Fatalf("Back went to %+v", top)
	}
	r.tt.Back()
	r.pass(time.Second)
	if top := r.a.top(); top != nil {
		t.Fatalf("the second Back went to %+v", top)
	}
}

type twinBackend struct{ emptyBackend }

func (b *twinBackend) Snapshot() Snapshot {
	up := func(name string, sessions ...dc.SessionRow) Machine {
		return Machine{Name: name, Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Up: true, Opened: 1, Read: 1, Sessions: sessions}}
	}
	return Snapshot{Machines: []Machine{
		up("laptop", dc.SessionRow{ID: "1", Name: "web", Dir: "web"}),
		up("server", dc.SessionRow{ID: "2", Name: "web", Dir: "web"}, dc.SessionRow{ID: "3", Name: "docs", Dir: "docs"}),
	}}
}

// TestSessionsWithOneName: two sessions with the same name say their machine.
func TestSessionsWithOneName(t *testing.T) {
	a := New(&twinBackend{}, Hooks{}, Settings{})
	a.SetTab(TabSessions)
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	frames(tt)
	all := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{meta("laptop", shortPath("web")), meta("server", shortPath("web"))} {
		if !strings.Contains(all, want) {
			t.Errorf("no row says %q: %q", want, all)
		}
	}
	if strings.Contains(all, meta("server", shortPath("docs"))) {
		t.Error("a session with a name of its own says its machine again")
	}
	a.SetTab(TabInbox)
	frames(tt)
	click(t, tt, "Show sessions")
	frames(tt)
	if a.tab != TabSessions {
		t.Error("Show sessions does not show them")
	}
}

// TestHoldOnNothingOffersPaste: a finger held on an empty cell chooses no
// blank. It offers Paste, and the next touch takes that away.
func TestHoldOnNothingOffersPaste(t *testing.T) {
	f := shell(t, 20, 3)
	f.x = 300
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	frames(f.tt)
	if f.p.Term().HasSelection() || f.tt.HasText("Copy") || !f.tt.HasText("Paste") {
		t.Fatalf("the screen shows %q", f.tt.Texts())
	}
	f.x = 60
	f.down()
	f.up()
	frames(f.tt)
	if f.tt.HasText("Paste") {
		t.Error("Paste stays after another touch")
	}
}

// TestLatestShowsWithAHiddenSelection: chosen text that scrolled away does not
// hide the way back.
func TestLatestShowsWithAHiddenSelection(t *testing.T) {
	f := shell(t, 20, 500)
	f.x = 40
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	f.y = 200
	for range 4 {
		f.down()
		f.drag(0, 400, 20)
		f.rest()
		f.up()
		f.y = 200
	}
	frames(f.tt)
	if !f.p.Term().HasSelection() || !f.tt.HasText("Latest") {
		t.Fatalf("selection %v, the screen shows %q", f.p.Term().HasSelection(), f.tt.Texts())
	}
}

// TestToastLeavesTheTerminalFree: a message covers no text of the pane.
func TestToastLeavesTheTerminalFree(t *testing.T) {
	for _, wide := range []bool{false, true} {
		a, _, tt := splitView(t, wide)
		a.toast, a.toastAt = "The pane did not close.", a.now()
		frames(tt)
		msg, ok := tt.Find("The pane did not close.")
		if !ok {
			t.Fatal("no message")
		}
		all := tt.AccessAll()
		at := slices.IndexFunc(all, func(n ui.AccessInfo) bool { return strings.Contains(n.Name, "$ git status") })
		if at < 0 {
			t.Fatal("no terminal")
		}
		term := all[at].Bounds
		if msg.Y+msg.H+12 > term.Y {
			t.Errorf("wide %v: the message ends at %v, the terminal starts at %v", wide, msg.Y+msg.H+12, term.Y)
		}
	}
}

// TestSplitSaysWhatHappens: a phone says that it shows one pane, and a tablet
// gives two panes beside each other the room of the list.
func TestSplitSaysWhatHappens(t *testing.T) {
	const note = "This screen shows one pane at a time. Change panes with the tabs."
	_, _, tt := splitView(t, false)
	click(t, tt, "Split")
	frames(tt)
	if !tt.HasText(note) {
		t.Errorf("the phone shows %q", tt.Texts())
	}
	a, b, tt := splitView(t, true)
	click(t, tt, "Split")
	frames(tt)
	if tt.HasText(note) {
		t.Error("the tablet says that it shows one pane")
	}
	if a.sidebarHidden {
		t.Fatal("the list is hidden before the split")
	}
	click(t, tt, "Right")
	until(t, tt, "the list keeps its room", func() bool { return a.sidebarHidden })
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.split["direction"] == "" {
		t.Error("no split was made")
	}
}
