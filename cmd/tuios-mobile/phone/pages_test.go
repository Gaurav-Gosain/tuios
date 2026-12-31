package phone_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var anIPhone = device{"iphone", 393, 852, 59, 0, 34, 0}

// TestEveryPageIsInReach: on each page no button and no text box is under the
// tabs or the keyboard, no path is cut at its end, and no pane has its raw id as
// its name.
func TestEveryPageIsInReach(t *testing.T) {
	mount := testWindow(t)
	for _, scale := range []float32{1, 1.3} {
		for _, sc := range screens {
			t.Run(sc.name, func(t *testing.T) {
				page, stop := phonetest.WatchPage()
				defer stop()
				r := mount(t, anIPhone, shellAgents)
				r.SetPreferences(ui.Preferences{TextScale: scale})
				sc.show(r)
				r.settle()
				for _, f := range page.Faults(r.Tester, ui.Size{Width: anIPhone.w, Height: anIPhone.h}, ui.Insets{Top: anIPhone.top, Bottom: anIPhone.bottom}) {
					t.Errorf("at %v: %s", scale, f)
				}
			})
		}
	}
}

func shellAgents(b *phonetest.Backend) {
	st := &b.Machines[0].State
	st.Agents = append([]dc.Agent{{Window: "9b0f7dc1aa", Session: "web", Name: "Terminal 9b0f7dc1", State: dc.AgentIdle, StateAt: phonetest.Ago(0)}}, st.Agents...)
	st.Agents = append(st.Agents, dc.Agent{Window: "5c22ab10aa", Session: "batch", Name: "Terminal 5c22ab10", Harness: "codex", State: dc.AgentIdle, StateAt: phonetest.Ago(0)})
}

// TestSendChoosesNoStranger: the sheet to send a file has agents only. The one
// that works in the project of the file is chosen, and nobody is when no agent
// works there.
func TestSendChoosesNoStranger(t *testing.T) {
	r := open(t, aPhone, shellAgents)
	r.walk("More", "Files", "web", "README.md", "Send to an agent")
	r.until("an agent of the project", func() bool { return r.named("Send to auth-refresh") })
	for _, n := range r.Texts() {
		if n == "Terminal 9b0f7dc1" || n == "Terminal 5c22ab10" {
			t.Errorf("the sheet has %q", n)
		}
	}
	r = open(t, aPhone, shellAgents)
	r.a.Incoming([]files.Taken{{Name: "a.png", Path: "/app/out/a.png", Size: 1000}}, nil)
	r.until("the sheet", func() bool { return r.named("Send. Choose an agent first.") })
	r.hides("The agent that you chose has left. Choose another one.")
	if err := r.Click("Send. Choose an agent first."); err == nil {
		r.settle()
	}
	r.never("give")
}

// TestOpenMakesTheFolder: the machine names the folder that takes files with ~,
// and the folder is not there yet. The button makes it and opens it, or says why
// the machine did not.
func TestOpenMakesTheFolder(t *testing.T) {
	for _, fails := range []bool{false, true} {
		r := open(t, aPhone)
		r.f.Access["devbox"] = files.Access{Files: true, Roots: []string{"~/Downloads/tuios"}}
		r.walk("More", "Files", "web")
		r.shows("README.md")
		r.walk("More for web", "Send files here")
		r.shows("This folder takes no files from this device.")
		if fails {
			r.f.Refused = &dc.VerbCallError{Code: "no_permission", Message: "EACCES"}
		}
		r.walk("Open ~/Downloads/tuios")
		r.asked("receive devbox")
		if fails {
			r.shows("devbox does not let its own user do this here. Choose another folder.")
			r.never("open devbox /home/me/Downloads/tuios")
			continue
		}
		r.asked("open devbox /home/me/Downloads/tuios")
	}
}

// TestPathsAreCutInTheMiddle: two long paths with one start do not look the same.
func TestPathsAreCutInTheMiddle(t *testing.T) {
	page, stop := phonetest.WatchPage()
	defer stop()
	const home = "/srv/homes/of-the-people-who-build-the-product/me"
	r := open(t, anIPhone, func(b *phonetest.Backend) {
		for i := range b.Machines[0].State.Sessions {
			ss := &b.Machines[0].State.Sessions[i]
			ss.Cwd = home + "/src/clients/north/" + ss.Name
		}
	})
	r.f.Home = home
	r.walk("More", "Files")
	r.until("the home folder", func() bool { return r.HasText("~/src/clients/north/web") })
	for _, f := range page.Faults(r.Tester, ui.Size{Width: anIPhone.w, Height: anIPhone.h}, ui.Insets{Top: anIPhone.top, Bottom: anIPhone.bottom}) {
		t.Error(f)
	}
}

// TestEmptyPagesLookTheSame: a page that waits for the first machine has one kind
// of title and one kind of button.
func TestEmptyPagesLookTheSame(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		var heads []float32
		var wide []float32
		for _, way := range [][]string{{"More", "Board"}, {"More", "Files"}} {
			page, stop := phonetest.WatchPage()
			r := open(t, d, func(b *phonetest.Backend) { b.Machines = nil })
			for _, name := range way {
				r.pressStart(name)
			}
			title, button, ok := page.Empty()
			stop()
			if !ok || button.W == 0 {
				t.Fatalf("%s: %v has no title or no button: %q", d.name, way, r.Texts())
			}
			heads, wide = append(heads, title.H, title.X, title.Y), append(wide, button.W, button.X, button.H)
		}
		if !slices.Equal(heads[:3], heads[3:]) || !slices.Equal(wide[:3], wide[3:]) {
			t.Errorf("%s: titles %v, buttons %v", d.name, heads, wide)
		}
	}
}

func (r *rig) pressStart(name string) {
	r.t.Helper()
	r.tap(r.starts(name).Name)
}

// TestThePageStaysBehindItsSheet: the page behind a sheet does not move and does
// not change its size, because a phone draws all of it again for that.
func TestThePageStaysBehindItsSheet(t *testing.T) {
	r := open(t, aPhone)
	place := func() ui.Rect {
		at, ok := r.Find("At work")
		if !ok {
			t.Fatalf("no title: %q", r.Texts())
		}
		return at
	}
	was := place()
	r.tap("Change the look of Home")
	r.Advance(time.Second)
	if now := place(); now != was {
		t.Errorf("the top of the page went from %v to %v", was, now)
	}
}

// TestAMenuKeepsCloseInReach: on the smallest screen with larger text the last
// row of the menu of a pane shows without a scroll, and the actions are one step
// away.
func TestAMenuKeepsCloseInReach(t *testing.T) {
	d := device{"small", 320, 568, 20, 0, 0, 0}
	r := openPane(t, d, "w1", func(b *phonetest.Backend) { b.Machines[0].State.Agents[0].State = dc.AgentWorking })
	r.SetPreferences(ui.Preferences{TextScale: 1.3})
	r.pass(time.Second)
	r.press("Pane menu")
	r.pass(time.Second)
	for _, name := range []string{"Stop the work", "More for this pane", "Close the pane"} {
		i, ok := r.AccessNamed(name)
		if !ok || i.Bounds.H < 44 || i.Bounds.H < i.UnclippedBounds.H-1 || i.Bounds.Y+i.Bounds.H > d.h {
			t.Errorf("%s is not whole on the screen: %v of %v", name, i.Bounds, i.UnclippedBounds)
		}
	}
	r.press("Pane actions")
	r.pass(time.Second)
	if !r.named("Paste") || r.named("Close the pane") {
		t.Errorf("the actions do not show: %q", r.Texts())
	}
}

// TestTheChosenTabIsWhole: a pane that opens from its conversation has its whole
// tab in the row, also when the names of the tabs come late.
func TestTheChosenTabIsWhole(t *testing.T) {
	r := openPane(t, aPhone, "w2", func(b *phonetest.Backend) {
		for i := range b.Machines[0].State.Agents {
			b.Machines[0].State.Agents[i].Name = "x"
		}
	})
	st := &r.b.Machines[0].State
	for i := range st.Agents {
		st.Agents[i].Name = "a-name-that-fills-most-of-the-row-" + st.Agents[i].Window
	}
	r.a.Redraw()
	r.pass(time.Second)
	i, ok := r.AccessByRole(ui.RoleTab, "shell")
	if !ok {
		t.Fatalf("no tab: %q", r.Texts())
	}
	if i.Bounds.W < i.UnclippedBounds.W-1 || i.Bounds.X < 0 || i.Bounds.X+i.Bounds.W > aPhone.w {
		t.Errorf("the tab shows %v of %v", i.Bounds, i.UnclippedBounds)
	}
}

// TestQuestionNameIsWhole: the card of a question shows the whole name of the
// agent, with its place on the next line.
func TestQuestionNameIsWhole(t *testing.T) {
	const name = "refactor-the-authentication-and-session-layer"
	for _, scale := range []float32{1, 1.3} {
		page, stop := phonetest.WatchPage()
		r := open(t, anIPhone, func(b *phonetest.Backend) {
			st := &b.Machines[0].State
			for i := range st.Agents {
				st.Agents[i].Name = name
			}
		})
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0])
		r.settle()
		for _, i := range r.AccessAll() {
			if i.Role == ui.RoleButton && len(i.Name) > len(name) && i.Name[:len(name)] == name {
				_ = r.Click(i.Name)
				break
			}
		}
		r.settle()
		if !r.named("Later: " + name) {
			t.Fatalf("no question is open: %q", r.Texts())
		}
		n := 0
		for _, f := range page.Names() {
			n++
			if f.Cut {
				t.Errorf("at %v the name is cut", scale)
			}
			later, _ := r.AccessNamed("Later: " + name)
			if f.X+f.W > later.Bounds.X+1 {
				t.Errorf("at %v the name is under Later", scale)
			}
		}
		if n == 0 {
			t.Errorf("at %v no name shows", scale)
		}
		stop()
	}
}
