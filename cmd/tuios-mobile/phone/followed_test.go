package phone_test

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
		r.until("the app reads the panes", func() bool { return len(read) > 0 })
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
	synctest.Test(t, checkIdleTerminal)
}

func checkIdleTerminal(t *testing.T) {
	var reads atomic.Int32
	r := terminal(t, aTablet, func(b *phonetest.Backend) {
		b.OnRead = func(string) { reads.Add(1) }
	})
	quiet := func(seconds int) {
		for range seconds {
			r.Advance(time.Second)
			synctest.Wait()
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
					return r.HasText("This project ended. Look at the list of projects.") || slices.ContainsFunc(r.Texts(), func(s string) bool { return strings.Contains(s, "This project ended") })
				})
				ended.none(t)
				return
			}
			if p := ended.next(r); p["session"] != "site" {
				t.Errorf("the app ended %v", p["session"])
			}
		})
	}
}

// TestEndWhileTheNameMoves: another project takes the name between the last look
// and the action. The machine refuses, and the app ends the project that the
// question is about, under its new name.
func TestEndWhileTheNameMoves(t *testing.T) {
	var asked []string
	r := projects(t, aPhone, withIDs, func(b *phonetest.Backend) {
		b.On["kill-session"] = func(_ string, p map[string]any) (any, error) {
			asked = append(asked, p["session"].(string)+" "+p["if_session_id"].(string))
			if len(asked) > 1 {
				return nil, nil
			}
			b.Change(func() {
				b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "web", ID: "s2"}, {Name: "site", ID: "s1"}}
			})
			return nil, &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Message: "no", Hint: &dc.VerbHint{Param: "if_session_id"}}
		}
	})
	r.tap(r.starts("Menu of web").Name)
	r.tap(r.starts("End the project").Name)
	r.until("the question shows", func() bool { return r.HasText("End web?") })
	r.tap("End the project")
	r.until("the project ends", func() bool { return len(r.called("kill-session")) > 1 })
	if want := []string{"web s1", "site s1"}; !slices.Equal(asked, want) {
		t.Errorf("the app asked for %q, want %q", asked, want)
	}
}

// TestAnOlderDaemonKeepsItsProject: a daemon that cannot compare does not get the
// end of a project, because another one can have the name now.
func TestAnOlderDaemonKeepsItsProject(t *testing.T) {
	r := projects(t, aPhone, withIDs, func(b *phonetest.Backend) { b.OldDaemon = true })
	r.tap(r.starts("Menu of web").Name)
	r.tap(r.starts("End the project").Name)
	r.until("the question shows", func() bool { return r.HasText("End web?") })
	r.tap("End the project")
	r.until("the app says so", func() bool { return r.HasText("Update tuios on devbox to do this from here.") })
	if got := r.called("kill-session"); len(got) > 0 {
		t.Errorf("the app sent %q", got)
	}
}

// TestCloseWhileThePaneEnds: the finger is on the x of a pane, and the pane
// ends on the machine. The pane that takes its place stays.
func TestCloseWhileThePaneEnds(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, phone.WithWorkers(func(t *testing.T) {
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
				synctest.Wait()
			}
			if r.named("Close one") {
				t.Fatalf("the pane still shows: %q", r.Texts())
			}
			r.FingerUp(p)
			r.settle()
			synctest.Wait()
			closed.none(t)
		}))
	}
}

// TestCloseInTheTrayWhileThePaneEnds: Close pane of the key bar is for the pane
// that was open when the finger went down.
func TestCloseInTheTrayWhileThePaneEnds(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, phone.WithWorkers(func(t *testing.T) {
			var closed asked
			r := openPane(t, d, "p1", func(b *phonetest.Backend) {
				b.Panes = []dc.WindowRow{{ID: "p1", DisplayName: "one", Focused: true}, {ID: "p2", DisplayName: "two"}}
				b.Tree = &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "p1"}, B: &phone.Tree{Pane: "p2"}}
			})
			closed = ask(r.b, "close-window", nil)
			r.tap("Actions")
			r.tap("Prefix")
			p := mid(r.box("Close pane"))
			r.FingerDown(p)
			r.Frame()
			r.b.Change(func() { r.b.Panes, r.b.Tree = r.b.Panes[1:], &phone.Tree{Pane: "p2"} })
			for range 90 {
				r.Advance(50 * time.Millisecond)
				synctest.Wait()
			}
			r.until("the next pane shows", func() bool { return r.onScreen("Terminal two") })
			r.FingerUp(p)
			r.settle()
			synctest.Wait()
			closed.none(t)
		}))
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

// TestTheOpenMenuStaysWithItsProject: the menu of a project is open, and the
// machine gives the name to another one. Each line of the menu is still for the
// project that it was opened for, and the menu closes when that one ends.
func TestTheOpenMenuStaysWithItsProject(t *testing.T) {
	menu := func(t *testing.T, d device) (*rig, asked, asked) {
		var ended, named asked
		r := projects(t, d, withIDs, func(b *phonetest.Backend) {
			ended, named = ask(b, "kill-session", nil), ask(b, "rename-session", nil)
		})
		r.tap(r.starts("Menu of web").Name)
		r.sessions(dc.SessionRow{Name: "site", ID: "s1"}, dc.SessionRow{Name: "web", ID: "new"})
		return r, ended, named
	}
	for _, d := range devices {
		t.Run(d.name+" end", func(t *testing.T) {
			r, ended, _ := menu(t, d)
			r.tap(r.starts("End the project").Name)
			r.until("the question names the project", func() bool { return r.HasText("End site?") })
			r.tap("End the project")
			if p := ended.next(r); p["session"] != "site" {
				t.Errorf("the app ended %v", p["session"])
			}
		})
		t.Run(d.name+" rename", func(t *testing.T) {
			r, _, named := menu(t, d)
			r.tap("Rename the project")
			r.write("Name", "x")
			r.tap("Rename")
			if p := named.next(r); p["session"] != "site" {
				t.Errorf("the app renamed %v", p["session"])
			}
		})
		t.Run(d.name+" ended", func(t *testing.T) {
			r, _, _ := menu(t, d)
			r.sessions(dc.SessionRow{Name: "web", ID: "new"})
			r.sees("The project web ended.")
			if r.named("Rename the project") {
				t.Error("the menu of the ended project is still open")
			}
		})
	}
}

// TestTuiosStartsAgainBeforeTheAnswer: a question is open while tuios starts
// again on the machine. The answer sends nothing, and says why. A new name that
// the person typed stays in the box.
func TestTuiosStartsAgainBeforeTheAnswer(t *testing.T) {
	again := func(r *rig) {
		r.b.Change(func() { r.b.Machines[0].State.Daemon = "two" })
		r.a.Redraw()
		r.settle()
	}
	first := func(b *phonetest.Backend) { b.Machines[0].State.Daemon = "one" }
	t.Run("end", func(t *testing.T) {
		var ended asked
		r := projects(t, aPhone, withIDs, first, func(b *phonetest.Backend) { ended = ask(b, "kill-session", nil) })
		r.tap(r.starts("Menu of web").Name)
		r.tap(r.starts("End the project").Name)
		r.until("the question shows", func() bool { return r.HasText("End web?") })
		again(r)
		r.tap("End the project")
		r.until("the app says so", func() bool { return r.HasText("The project did not end: tuios on devbox started again.") })
		ended.none(t)
	})
	t.Run("rename", func(t *testing.T) {
		var named asked
		r := projects(t, aPhone, withIDs, first, func(b *phonetest.Backend) { named = ask(b, "rename-session", nil) })
		r.tap(r.starts("Menu of web").Name)
		r.tap("Rename the project")
		r.write("Name", "x")
		again(r)
		r.tap("Rename")
		r.until("the app says so", func() bool { return r.HasText("The name did not change: tuios on devbox started again.") })
		named.none(t)
		r.tap("Rename")
		if p := named.next(r); !strings.HasSuffix(p["name"].(string), "x") {
			t.Errorf("the new name is %q", p["name"])
		}
	})
}
