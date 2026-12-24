package phone_test

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func withIDs(b *phonetest.Backend) {
	st := &b.Machines[0].State
	st.Sessions = slices.Clone(st.Sessions)
	st.Sessions[0].ID, st.Sessions[1].ID = "s1", "s2"
	b.On = map[string]func(string, map[string]any) (any, error){"list-sessions": func(string, map[string]any) (any, error) {
		return map[string]any{"sessions": b.Machines[0].State.Sessions}, nil
	}}
}

func kept() phone.Hooks {
	var disk sync.Map
	return phone.Hooks{Keep: func(name string, data []byte) error { disk.Store(name, data); return nil }, Kept: func(name string) []byte {
		data, _ := disk.Load(name)
		b, _ := data.([]byte)
		return b
	}}
}

func (r *rig) sessions(rows ...dc.SessionRow) {
	r.b.Change(func() { r.b.Machines[0].State.Sessions = rows })
	r.a.Redraw()
	r.settle()
}

// TestSlowLinkShowsThePanes: each read takes longer than the time between two
// reads, and its panes show all the same.
func TestSlowLinkShowsThePanes(t *testing.T) {
	read, finish := make(chan bool, 1), make(chan bool)
	r := open(t, aPhone, func(b *phonetest.Backend) {
		b.OnRead = func(verb string) {
			if verb == "windows" {
				read <- true
				<-finish
			}
		}
	})
	t.Cleanup(func() { close(finish) })
	r.a.SetTab(phone.TabTerminal)
	slow := func() {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); len(read) == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the app does not read the panes")
			}
			r.Frame()
		}
		r.Advance(4200 * time.Millisecond)
		<-read
		finish <- true
	}
	slow()
	r.until("the panes do not show after one read", func() bool { return r.onScreen("Terminal auth-refresh") })
	r.b.Change(func() {
		r.b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh"}, {ID: "w2", DisplayName: "shell"}, {ID: "w3", DisplayName: "notes"}}
	})
	r.Advance(4 * time.Second)
	slow()
	r.until("a new pane does not show after one read", func() bool { return r.HasText("notes") })
}

// TestAnIdleTerminalPageStaysIdle: the panes that a machine lists again and
// again read nothing else and change nothing.
func TestAnIdleTerminalPageStaysIdle(t *testing.T) {
	var reads atomic.Int32
	r := terminal(t, aTablet, func(b *phonetest.Backend) {
		b.OnRead = func(string) { reads.Add(1) }
	})
	quiet := func(seconds int) {
		for range seconds {
			r.settle()
			time.Sleep(time.Millisecond)
		}
	}
	quiet(10)
	from, snaps := reads.Load(), r.b.Snapshots()
	quiet(40)
	if reads.Load() == from {
		t.Fatal("the page does not read the panes")
	}
	if n := r.b.Snapshots() - snaps; n > 0 {
		t.Errorf("40 seconds with nothing new read the whole app %d times", n)
	}
}

// TestAnotherProjectTakesTheName: the page of a project stays at its own
// session, by its id, when the machine gives the name to a new one.
func TestAnotherProjectTakesTheName(t *testing.T) {
	r := terminal(t, aTablet, withIDs)
	r.sessions(dc.SessionRow{Name: "web", ID: "new"}, dc.SessionRow{Name: "renamed", ID: "s1"})
	if !r.onScreen("Other terminals, renamed") {
		t.Fatalf("the page follows the name: %q", r.Texts())
	}
	if calls := r.b.Calls(); calls[len(calls)-1] == "windows devbox web" {
		t.Error("the page reads the panes of the other project")
	}
	r.sessions(dc.SessionRow{Name: "renamed", ID: "third"}, dc.SessionRow{Name: "web", ID: "new"})
	r.sees("The project renamed ended.")
}

// TestTheAppStartsAtItsOwnProject: also after a start, the terminal page keeps
// to the session and not to its name.
func TestTheAppStartsAtItsOwnProject(t *testing.T) {
	hooks := kept()
	r := openWith(t, aTablet, hooks, withIDs)
	r.a.SetTab(phone.TabTerminal)
	r.settle()
	r = openWith(t, aTablet, hooks, withIDs, func(b *phonetest.Backend) {
		b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "web", ID: "new", LastActive: 9}, {Name: "renamed", ID: "s1"}}
	})
	r.a.SetTab(phone.TabTerminal)
	r.settle()
	if !r.onScreen("Other terminals, renamed") {
		t.Fatalf("the page is not at its project: %q", r.Texts())
	}
}

// TestEndTheRightProject: the answer to a question ends the project that the
// question is about, under the name that it has then.
func TestEndTheRightProject(t *testing.T) {
	for name, rows := range map[string][]dc.SessionRow{
		"renamed": {{Name: "web", ID: "new"}, {Name: "site", ID: "s1"}},
		"":        {{Name: "web", ID: "new"}},
	} {
		t.Run("now at "+name, func(t *testing.T) {
			var ended asked
			r := projects(t, aPhone, withIDs, func(b *phonetest.Backend) { ended = ask(b, "kill-session", nil) })
			r.tap(r.starts("Menu of web").Name)
			r.tap(r.starts("End the project").Name)
			r.until("the question shows", func() bool { return r.HasText("End web?") })
			r.b.Change(func() { r.b.Machines[0].State.Sessions = rows })
			r.tap("End the project")
			if name == "" {
				r.until("the app says so", func() bool {
					return r.HasText("The project ended before.") || slices.ContainsFunc(r.Texts(), func(s string) bool { return strings.Contains(s, "ended before") })
				})
				ended.none(t)
				return
			}
			if p := ended.next(t); p["session"] != "site" {
				t.Errorf("the app ended %v", p["session"])
			}
		})
	}
}

// TestCloseWhileThePaneEnds: the finger is on the x of a pane, and the pane
// ends on the machine. The pane that takes its place stays.
func TestCloseWhileThePaneEnds(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var closed asked
			r := terminal(t, d, func(b *phonetest.Backend) {
				b.Panes = []dc.WindowRow{{ID: "p1", DisplayName: "one", Focused: true}, {ID: "p2", DisplayName: "two"}, {ID: "p3", DisplayName: "three"}}
				b.Tree = &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "p1"}, B: &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "p2"}, B: &phone.Tree{Pane: "p3"}}}
				closed = ask(b, "close-window", nil)
			})
			p := mid(r.box("Close one"))
			r.FingerDown(p)
			r.Frame()
			r.b.Change(func() {
				r.b.Panes = r.b.Panes[1:]
				r.b.Tree = &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "p2"}, B: &phone.Tree{Pane: "p3"}}
			})
			for range 90 {
				r.Advance(50 * time.Millisecond)
				time.Sleep(time.Millisecond)
			}
			if r.named("Close one") {
				t.Fatalf("the pane still shows: %q", r.Texts())
			}
			r.FingerUp(p)
			r.settle()
			closed.none(t)
		})
	}
}

// TestCloseInTheTrayWhileThePaneEnds: Close pane of the key bar is for the pane
// that was open when the finger went down.
func TestCloseInTheTrayWhileThePaneEnds(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var closed asked
			r := openPane(t, d, "p1", func(b *phonetest.Backend) {
				b.Panes = []dc.WindowRow{{ID: "p1", DisplayName: "one", Focused: true}, {ID: "p2", DisplayName: "two"}}
				b.Tree = &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "p1"}, B: &phone.Tree{Pane: "p2"}}
			})
			closed = ask(r.b, "close-window", nil)
			r.tap("Actions")
			p := mid(r.box("Close pane"))
			r.FingerDown(p)
			r.Frame()
			r.b.Change(func() { r.b.Panes, r.b.Tree = r.b.Panes[1:], &phone.Tree{Pane: "p2"} })
			for range 90 {
				r.Advance(50 * time.Millisecond)
				time.Sleep(time.Millisecond)
			}
			r.until("the next pane shows", func() bool { return r.onScreen("Terminal two") })
			r.FingerUp(p)
			r.settle()
			closed.none(t)
		})
	}
}

// TestDraftFollowsTheProject: a person types to an agent, and its project gets
// another name on the machine. The words stay in the box.
func TestDraftFollowsTheProject(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d, withIDs)
			r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0])
			r.settle()
			row := phone.BuildInbox(r.b.Machines, "").Working[0]
			if err := r.Focus("Add a message"); err != nil {
				t.Fatal(err)
			}
			r.Type("also run the tests")
			r.settle()
			r.b.Change(func() {
				st := &r.b.Machines[0].State
				st.Sessions, st.Agents = slices.Clone(st.Sessions), slices.Clone(st.Agents)
				for i := range st.Sessions {
					if st.Sessions[i].Name == row.Session() {
						st.Sessions[i].Name = "site"
					}
				}
				for i := range st.Agents {
					if st.Agents[i].Session == row.Session() {
						st.Agents[i].Session = "site"
					}
				}
			})
			r.a.Redraw()
			r.settle()
			r.hides("Closed")
			var got string
			r.b.OnQueue = func(_ string, q dc.QueuedPrompt) (string, error) { got = q.Session + ": " + q.Text; return "q1", nil }
			r.tap("Send")
			r.until("the message goes", func() bool {
				return slices.ContainsFunc(r.b.Calls(), func(c string) bool { return strings.HasPrefix(c, "queue ") })
			})
			if got != "site: also run the tests" {
				t.Errorf("the message goes as %q", got)
			}
		})
	}
}
