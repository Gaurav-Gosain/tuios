package phone_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func projects(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
	t.Helper()
	r := open(t, d, prep...)
	r.a.SetTab(phone.TabProjects)
	r.settle()
	return r
}

func (r *rig) did(verb string) bool {
	return slices.ContainsFunc(r.b.Calls(), func(c string) bool { return strings.HasPrefix(c, verb+" ") })
}

// TestProjectLeadsToItsParts: the card of a project leads to its agents, its
// terminals and a new agent in it.
func TestProjectLeadsToItsParts(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := projects(t, d)
			for _, want := range []string{"web", "api", "tuios", "infra", "dark-mode", "docs-sync"} {
				r.sees(want)
			}
			r.tap("Open the terminal of web")
			if !r.back() {
				t.Fatal("Back does not leave the terminal")
			}
			r.sees("New project")
			r.tap("Start an agent in api")
			r.sees("New agent")
			r.back()
			r.sees("New project")
		})
	}
}

// TestProjectsOfOneMachine: a chip leaves the projects of its machine.
func TestProjectsOfOneMachine(t *testing.T) {
	r := projects(t, aPhone)
	r.tap("laptop")
	r.sees("docs-sync")
	r.hides("dark-mode")
	r.tap("All machines")
	r.sees("dark-mode")
}

// TestLongProjectShowsFew: a project with many agents shows a few, and the rest
// on a touch.
func TestLongProjectShowsFew(t *testing.T) {
	r := projects(t, aPhone, func(b *phonetest.Backend) {
		st := &b.Machines[1].State
		for i := range 9 {
			st.Agents = append(st.Agents, dc.Agent{Window: "x" + strconv.Itoa(i), Session: "tuios", Name: "worker-" + strconv.Itoa(i), Harness: "codex", State: dc.AgentIdle, StateAt: phonetest.Ago(0)})
		}
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
		b.Machines = b.Machines[1:2]
	})
	r.hides("worker-8")
	r.tap("Show all 10 agents")
	r.sees("worker-8")
}

// TestProjectChanges: the menu of a project renames and ends it. An end asks
// first and says what stops.
func TestProjectChanges(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := projects(t, d)
			menu := func() { r.tap("Menu of web, devbox · ~/src/web") }
			menu()
			r.tap("Rename the project")
			r.sees("Rename")
			r.tap("Cancel")
			menu()
			r.tap("End the project, All its programs stop")
			r.until("the question shows", func() bool { return r.HasText("End web?") })
			if r.did("kill-session") {
				t.Fatal("the project ended before the answer")
			}
			r.sees("Its 2 terminals close, and the programs in them stop.")
			r.tap("End the project")
			r.until("the project ends", func() bool { return r.did("kill-session") })
		})
	}
}

// TestProjectsWithoutTheRight: a device that may only look changes nothing, and
// says how to allow it.
func TestProjectsWithoutTheRight(t *testing.T) {
	r := projects(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0].Rights = allows("list")
	})
	r.tap("Start an agent in web")
	r.hides("New agent")
	r.tap("OK")
	r.tap("Menu of web, devbox · ~/src/web")
	r.tap("Rename the project")
	if r.did("rename-session") || r.did("windows") {
		t.Fatalf("the app asked %q", r.b.Calls())
	}
}

func TestNoProjects(t *testing.T) {
	r := projects(t, aPhone, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].State = appui.State{Up: true}
	})
	r.sees("No projects yet")
	r.tap("New project")
	r.sees("New project on devbox")
	r = projects(t, aPhone)
	r.tap("New project")
	r.tap("laptop, 1 project")
	r.sees("New project on laptop")
}

// TestTheCodesOfTheDaemonDoNotShow: a reason that is a code tells a person
// nothing, so the row shows the task. A reason in words shows.
func TestTheCodesOfTheDaemonDoNotShow(t *testing.T) {
	ag := dc.Agent{Session: "web", Window: "w1", Harness: "claude-code", State: "unknown", Meta: map[string]any{"prompt": "Add a dark mode switch"}}
	for _, code := range []string{"no_output", "no_state", "sign_in_pending", "silent"} {
		ag.Reason = code
		row := phone.Row{Machine: "devbox", Agent: &ag}
		if got := row.Line(); got != "" {
			t.Errorf("the reason %s shows as %q", code, got)
		}
		if got := row.Task(); got != "Add a dark mode switch" {
			t.Errorf("with the reason %s the task is %q", code, got)
		}
	}
	ag.Reason = "the API refused the key"
	if got := (phone.Row{Machine: "devbox", Agent: &ag}).Line(); got != ag.Reason {
		t.Errorf("a reason in words shows as %q", got)
	}
}

func TestProjectRowsShowPendingQuestions(t *testing.T) {
	r := projects(t, aPhone)
	prompt := r.starts("flaky-tests, ").UnclippedBounds
	working := r.starts("billing-split, ").UnclippedBounds
	if prompt.H <= working.H || prompt.Y+prompt.H > working.Y {
		t.Fatalf("The pending question needs a second line before the working agent. %v and %v", prompt, working)
	}
	if !level(prompt.X, working.X) || !level(prompt.W, working.W) {
		t.Errorf("Agent rows have different edges. %v and %v", prompt, working)
	}
}

func TestFirstProjectQuestionClearsTabs(t *testing.T) {
	r := projects(t, device{name: "short", w: 320, h: 568, top: 20})
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	filter := r.box("All machines")
	if filter.W < 168 || filter.H < 44 {
		t.Errorf("The names need more room at double text size. %v", filter)
	}
	menu := r.starts("Menu of web, ").UnclippedBounds
	terminal := r.box("Open the terminal of web")
	add := r.box("Start an agent in web")
	if menu.X+menu.W > terminal.X || terminal.X+terminal.W > add.X || add.X+add.W > 320 {
		t.Errorf("The actions overlap. %v, %v and %v", menu, terminal, add)
	}
	first := r.starts("auth-refresh, ").UnclippedBounds
	if first.Y+first.H > r.box("Home").Y {
		t.Errorf("The tabs cover the first question. %v", first)
	}
}
