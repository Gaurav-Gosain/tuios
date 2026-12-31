package phone_test

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var views = []string{"Needs you", "Start work", "By project"}

func (r *rig) view(name string) {
	r.t.Helper()
	r.tap("Change the look of Home")
	r.tap(name)
	r.settle()
	r.tap("Close")
	r.settle()
}

// TestHomeViewChangesAtOnce: a touch on a picture changes Home behind the
// sheet, and the device keeps the choice.
func TestHomeViewChangesAtOnce(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			var saved phone.Settings
			r.a.Hooks.SaveSettings = func(s phone.Settings) { saved = s }
			r.sees("2 need you")
			r.tap("Change the look of Home")
			r.tap("By project")
			r.settle()
			if !r.HasText("Projects") {
				t.Error("Home did not change behind the sheet")
			}
			if saved.HomeView != "projects" {
				t.Errorf("the device keeps %q", saved.HomeView)
			}
			again := open(t, d)
			again.a.Hooks.SaveSettings = nil
			again.sees("2 need you")
		})
	}
}

// TestThePageStaysBackAtAChoice: under the sheet the page is smaller, and stays
// so while the person chooses.
func TestThePageStaysBackAtAChoice(t *testing.T) {
	r := open(t, aPhone)
	edge := func() [3]uint8 {
		img := r.Image()
		c := img.RGBAAt(2, img.Rect.Dy()/8)
		return [3]uint8{c.R, c.G, c.B}
	}
	r.tap("Change the look of Home")
	r.settle()
	back := edge()
	for _, name := range []string{"By project", "Start work", "Needs you"} {
		r.tap(name)
		r.settle()
		if now := edge(); now != back {
			t.Errorf("after %q the edge is %v, not %v", name, now, back)
		}
	}
	r.tap("Close")
	r.settle()
	if edge() == back {
		t.Error("the page does not come back")
	}
}

// TestAViewThatIsNotWholeIsNotShown: a device that kept a view that no list
// has shows the first one.
func TestAViewThatIsNotWholeIsNotShown(t *testing.T) {
	r := open(t, aPhone)
	r.a.SetHome("gone")
	r.settle()
	r.sees("2 need you")
}

// TestEveryViewShowsTheQuestions: no view hides a question, and one touch opens
// it.
func TestEveryViewShowsTheQuestions(t *testing.T) {
	for _, d := range devices {
		for _, v := range views {
			t.Run(d.name+"/"+v, func(t *testing.T) {
				r := open(t, d)
				r.view(v)
				r.sees("auth-refresh")
				r.sees("flaky-tests")
			})
		}
	}
}

// TestProjectsViewLeadsToTheQuestions: the count over the tabs lists the
// questions, a touch opens one, and with one question the count opens it.
func TestProjectsViewLeadsToTheQuestions(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.a.SetHome("projects")
			r.settle()
			r.tap("2 need you")
			r.settle()
			r.sees("Questions")
			r.back()
			r.settle()
			r.hides("Questions")
			for i := range r.b.Machines {
				st := &r.b.Machines[i].State
				st.Items = slices.DeleteFunc(st.Items, func(it dc.AttentionItem) bool { return it.ID == "a2" })
				for j := range st.Agents {
					if st.Agents[j].Name == "flaky-tests" {
						st.Agents[j].State = dc.AgentIdle
					}
				}
				st.Inbox = appui.BuildInbox(st.Agents, st.Items)
			}
			r.a.Redraw()
			r.settle()
			r.tap("1 needs you")
			r.settle()
			if d.name == aPhone.name {
				r.hides("New project")
				if !r.back() {
					t.Fatal("Back does not leave the question")
				}
			}
			r.sees("1 needs you")
		})
	}
}

// TestProjectsAnswerFromTheCount: the count of the questions opens them with
// their answers, and one touch there allows a command.
func TestProjectsAnswerFromTheCount(t *testing.T) {
	r := open(t, aPhone)
	r.a.SetHome("projects")
	r.settle()
	r.hides("Allow once")
	r.tap("2 need you")
	r.sees("Allow once")
	r.tap("Allow once")
	r.until("the answer goes to the machine", func() bool { return r.did("decide") || r.did("answer") })
}

// TestAViewKeepsItsPlace: a view that the person comes back to is where it was.
func TestAViewKeepsItsPlace(t *testing.T) {
	r := open(t, aPhone, manyAgents)
	r.Scroll(ui.Point{X: 200, Y: 500}, 0, 700)
	r.settle()
	before, ok := r.AccessNamed("Finished")
	where := func() float32 { n, _ := r.AccessNamed("Finished"); return n.UnclippedBounds.Y }
	if !ok {
		t.Fatalf("nothing to look at: %q", r.Texts())
	}
	for _, id := range []string{"ask", "projects", "needs-you"} {
		r.a.SetHome(id)
		r.settle()
	}
	if y := where(); y != before.UnclippedBounds.Y {
		t.Errorf("the list moved from %v to %v", before.UnclippedBounds.Y, y)
	}
}

func manyAgents(b *phonetest.Backend) {
	m := &b.Machines[0]
	for i := range 20 {
		m.State.Agents = append(m.State.Agents, dc.Agent{Window: "x" + string(rune('a'+i)), Session: "batch", Name: "worker-" + string(rune('a'+i)), Harness: "claude-code", State: dc.AgentWorking, StateAt: phonetest.Ago(0)})
	}
	m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
}

// TestANoticeIsNoAgent: what a machine says about itself does not count as an
// agent that stopped, and no pane shows its id as a name.
func TestANoticeIsNoAgent(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		m := &b.Machines[1]
		m.State.Items = append(m.State.Items,
			dc.AttentionItem{ID: "n1", Kind: dc.AttentionErrored, Name: "Low memory", Summary: "tuios starts no new agents until 2 GB of memory is free.", Since: phonetest.Ago(0)},
			dc.AttentionItem{ID: "n2", Kind: dc.AttentionErrored, Session: "web", Window: "9ee74e35-77aa", Name: "web/9ee74e35", Summary: "exit status 1", Since: phonetest.Ago(0)})
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	})
	r.sees("2 at work, 1 stopped, 1 finished")
	for _, view := range views {
		r.view(view)
		for _, text := range r.Texts() {
			if len(text) >= 8 && (text == "web/9ee74e35" || text == "9ee74e35-77aa") {
				t.Errorf("%s shows the id of a pane as a name", view)
			}
		}
	}
	r.view(views[0])
	r.Scroll(ui.Point{X: 200, Y: 500}, 0, 2000)
	r.settle()
	r.sees("Low memory on laptop. tuios starts no new agents until 2 GB of memory is free.")
}

// TestTheListOfATablet: the line under the title of Home stays short, so that it
// does not wrap in the list, the name of an agent gets the room before its
// project, and a notice is in the middle of the page beside the list.
func TestTheListOfATablet(t *testing.T) {
	const name = "refund-path-tests"
	in := func(place string) *rig {
		return open(t, aTablet, func(b *phonetest.Backend) {
			m := &b.Machines[0]
			m.State.Agents = append(m.State.Agents, dc.Agent{Window: "x1", Session: place, Name: name, Harness: "claude-code", State: dc.AgentWorking, StateAt: phonetest.Ago(0)})
			m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
		})
	}
	r := in("web")
	r.sees("3 at work, 1 stopped, 1 finished")
	whole, _ := r.Find(name)
	if now, _ := in("customer-dashboard-redesign-phase-two").Find(name); now.W < whole.W-1 {
		t.Errorf("with a long project the name has %v, and with a short one %v", now.W, whole.W)
	}
	r.a.Toast("Saved.")
	r.settle()
	note, ok := r.Find("Saved.")
	if !ok || note.X < 500 {
		t.Errorf("the notice is at %v, over the list", note)
	}
}

// TestOneColumnOnItsSide: a phone on its side with large text has no room for a
// list beside a page. Home is the list, and Back leaves a page.
func TestOneColumnOnItsSide(t *testing.T) {
	r := open(t, device{name: "side", w: 874, h: 402, right: 44, bottom: 21, left: 44})
	r.SetPreferences(ui.Preferences{TextScale: 1.8})
	r.settle()
	r.sees("2 need you")
	r.hides("Open an agent to read its conversation.")
	r.tap("billing-split")
	r.settle()
	r.sees("Add a message")
	r.tap("Back")
	r.settle()
	r.sees("2 need you")
	r.walk("More", "Files", "web")
	r.shows("README.md")
	r.hides("Choose a file to read it here.")
}

func TestHomeSummaryOpensAnAgent(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.tap("Show agents")
			for _, name := range []string{"Stopped", "At work", "Finished", "Needs you"} {
				r.sees(name)
			}
			r.tap("billing-split, api · devbox")
			r.sees("Add a message")
			r.sees("billing-split")
			if r.named("Close") && r.named("billing-split, api · devbox") {
				t.Fatal("The agents sheet stayed open.")
			}
		})
	}
}

func TestHomeSummaryShowsFoldedAgents(t *testing.T) {
	r := open(t, aPhone, withTeam)
	r.hides("part-1")
	r.tap("Show agents")
	r.sees("part-1")
	r.sees("part-4")
	r.tap("Close")
	r.hides("part-1")
	r.sees("part-5")
}

func TestHomeShowsDecisionsBeforeActivity(t *testing.T) {
	r := open(t, aPhone)
	answer, summary := r.box("Allow once"), r.box("Show agents")
	if answer.H < 44 || answer.Y+answer.H > summary.Y || summary.H < 44 {
		t.Fatalf("Allow once at %v, agents at %v", answer, summary)
	}
	r.FingerDown(middle(summary))
	r.b.Change(func() { manyAgents(r.b) })
	r.a.Redraw()
	r.Advance(frame)
	if moved := r.box("Allow once"); moved != answer {
		t.Errorf("New work moved Allow once from %v to %v", answer, moved)
	}
	r.FingerUp(middle(summary))
	r.settle()
	if r.box("Needs you 2").Y >= r.box("Stopped 1").Y {
		t.Error("Questions must come first in the agent list.")
	}
}

func TestHomeKeepsAnswerAboveNotificationSetup(t *testing.T) {
	h := phone.Hooks{AskNotify: func() {}, NotifyBlocked: func() bool { return true }}
	r := openWith(t, aPhone, h)
	answer := r.box("Answer")
	if answer.H < 44 || answer.Y+answer.H > r.box("Show agents").Y || answer.Y+answer.H > aPhone.h-aPhone.bottom-80 {
		t.Fatalf("Answer at %v is out of reach", answer)
	}
	r.sees("Turn on")
	r.FingerDown(middle(answer))
	r.b.Change(func() { manyAgents(r.b) })
	r.a.Redraw()
	r.Advance(frame)
	if moved := r.box("Answer"); moved != answer {
		t.Errorf("New work moved Answer from %v to %v", answer, moved)
	}
	r.FingerUp(middle(answer))
	r.settle()
	r.sees("flaky-tests")
	row := phone.BuildInbox(r.b.Machines, "").Waiting[0]
	if !r.a.LooksAt(row.Machine, row.Session(), row.Window()) {
		t.Error("Answer did not open the second question.")
	}
}

func TestHomeCountsHelpersWithoutPanes(t *testing.T) {
	const label = "2 ask you, 15 helpers, 11 at work"
	r := open(t, aTablet, func(b *phonetest.Backend) { b.AddCrew(15) })
	r.hides("refund-path")
	r.tap(label)
	r.sees("Without a pane")
	r.sees("refund-path")
	r.sees("changelog")
	r.sees("parser-tests-3")
	r.b.Change(func() {
		state := &r.b.Machines[0].State
		lead := &state.Agents[2]
		lead.SubagentList = slices.Clone(lead.SubagentList)
		lead.SubagentList[0].State = "done"
		lead.SubagentList[0].Result = "Refunds verified"
		state.Inbox = appui.BuildInbox(state.Agents, state.Items)
	})
	r.a.Redraw()
	r.settle()
	r.sees("Finished, Refunds verified")
	r.tap("2 ask you, 15 helpers, 10 at work")
	r.hides("Without a pane")
	r.hides("refund-path")
}
