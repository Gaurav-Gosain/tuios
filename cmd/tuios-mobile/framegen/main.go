// Command framegen draws the phone app's screens with fixed data at the sizes
// of a phone and a tablet, dark and light, without a window:
//
//	cd cmd/tuios-mobile && GOWORK=off go run ./framegen -out DIR
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	draw2 "image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type shot struct {
	name          string
	prep          func(a *phone.App, b *phonetest.Backend)
	act           func(tt *ui.Tester)
	hooks         func(h *phone.Hooks)
	asked         bool
	onlyTerminals bool
	choose        bool
	keys          phone.KeyBarMode
	files         func(f *phonetest.Files)
	kept          string
}

type device struct {
	name   string
	w, h   float32
	insets ui.Insets
}

var devices = []device{
	{"phone", 402, 874, ui.Insets{Top: 62, Bottom: 34}},
	{"tablet", 1376, 1032, ui.Insets{Top: 32, Bottom: 20}},
}

func homeAs(view string) func(*phone.App, *phonetest.Backend) {
	return func(a *phone.App, _ *phonetest.Backend) { a.SetHome(view) }
}

func agentsOnly(b *phonetest.Backend, n int) {
	b.Machines = b.Machines[:2]
	for i := range b.Machines {
		st := &b.Machines[i].State
		st.Agents, st.Items = nil, nil
		for j := range n {
			if j%2 != i && n > 1 || n == 1 && i == 1 {
				continue
			}
			ss := st.Sessions[j%len(st.Sessions)].Name
			st.Agents = append(st.Agents, dc.Agent{Window: fmt.Sprintf("n%d", j), Session: ss, Name: fmt.Sprintf("worker-%d", j+1), Harness: []string{"claude-code", "codex"}[j%2], State: []string{dc.AgentWorking, dc.AgentIdle}[j/2%2], StateAt: phonetest.Ago(0)})
		}
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
	}
}

func click(name string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		phonetest.Reach(tt, name, func(d time.Duration) { tt.Advance(d) })
		if err := tt.Click(name); err != nil {
			log.Print(err)
		}
	}
}

func paneMenu(tt *ui.Tester) {
	name := "Menu of auth-refresh"
	if _, ok := tt.AccessNamed(name); !ok {
		name = "Pane menu"
	}
	click(name)(tt)
}

func projectMenu(tt *ui.Tester) {
	if _, ok := tt.AccessNamed("Project menu"); ok {
		click("Project menu")(tt)
		return
	}
	click("Other terminals, web")(tt)
}

func shots() []shot {
	tab := func(t phone.Tab) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, _ *phonetest.Backend) { a.SetTab(t) }
	}
	settle := func(tt *ui.Tester) {
		for range 20 {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(50 * time.Millisecond)
		}
	}
	steps := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for _, n := range names {
				click(n)(tt)
				settle(tt)
			}
		}
	}
	more := func(tt *ui.Tester) {
		tt.Scroll(ui.Point{X: 200, Y: 300}, 0, 2000)
		settle(tt)
	}
	reach := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for _, name := range names {
				err := tt.Click(name)
				for i := 0; err != nil && i < 12; i++ {
					tt.Scroll(ui.Point{X: 200, Y: 300}, 0, 160)
					settle(tt)
					err = tt.Click(name)
				}
				if err != nil {
					log.Print(err)
				}
				settle(tt)
			}
		}
	}
	press := func(tt *ui.Tester, name string) {
		settle(tt)
		for _, i := range tt.AccessAll() {
			if strings.HasPrefix(i.Name, name) && i.Bounds.W > 0 {
				p := ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H/2}
				tt.FingerDown(p)
				tt.Advance(700 * time.Millisecond)
				tt.FingerUp(p)
				settle(tt)
				return
			}
		}
	}
	write := func(open, in, text string, then ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			steps(open)(tt)
			if err := tt.Focus(in); err != nil {
				log.Print(err)
			}
			tt.Type(text)
			settle(tt)
			steps(then...)(tt)
		}
	}
	starts := func(a *phone.App, b *phonetest.Backend) {
		b.AnswerStarts()
		a.Hooks.Pick = func(int) ([][]byte, error) { return [][]byte{sample()}, nil }
		a.Hooks.Dictate = func() (string, error) { return "", nil }
	}
	pane := func(title string, prep ...func(*phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			for _, fn := range prep {
				fn(b)
			}
			a.Redraw()
			a.SetTab(phone.TabTerminal)
			a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: title}, false)
		}
	}
	hold := func(x, y float32) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			tt.Advance(300 * time.Millisecond)
			p := ui.Point{X: x, Y: y}
			tt.Touch(1, ui.TouchBegan, p)
			tt.FingerDown(p)
			tt.Advance(700 * time.Millisecond)
			tt.Touch(1, ui.TouchEnded, p)
			tt.FingerUp(p)
		}
	}
	agent := func(a *phone.App, b *phonetest.Backend) {
		b.On = map[string]func(string, map[string]any) (any, error){"list-keys": func(string, map[string]any) (any, error) {
			return map[string]any{"leader": "ctrl+b", "prefix_keys": map[string][]string{"split_vertical": {"|"}, "split_horizontal": {"-"}, "new_window": {"c"}, "prefix_next_window": {"n"}, "prefix_fullscreen": {"z"}, "last_pane": {";"}, "prefix_detach": {"d"}, "close_window": {"x"}}}, nil
		}}
		a.SetTab(phone.TabTerminal)
		a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	}
	paneMenu := func(tt *ui.Tester) {
		name := "Pane menu"
		if _, ok := tt.AccessNamed("Menu of auth-refresh"); ok {
			name = "Menu of auth-refresh"
		}
		tt.Advance(300 * time.Millisecond)
		click(name)(tt)
	}
	lost := func(b *phonetest.Backend) { b.PaneErr, b.PaneWaiting = phone.Offline, 12 }
	files := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			reach("Files")(tt)
			settle(tt)
			for _, n := range names {
				click(n)(tt)
				settle(tt)
			}
		}
	}
	team := func(b *phonetest.Backend) {
		m := &b.Machines[0]
		lead := m.State.Agents[slices.IndexFunc(m.State.Agents, func(ag dc.Agent) bool { return ag.Name == "billing-split" })].Window
		does := []string{"Editing internal/billing/tax.go", "", "Reading internal/billing/round.go", "Writing the table of currencies for the new price page", "Waiting for the database to start"}
		for i, name := range []string{"tax-rules", "invoice-pdf", "rounding", "currency-table", "migration-test", "docs"} {
			words := ""
			if i < len(does) {
				words = does[i]
			}
			m.State.Agents = append(m.State.Agents, dc.Agent{Window: "m" + strconv.Itoa(i), Session: "api", Name: name, Harness: "claude-code", State: dc.AgentWorking, Message: words,
				StateAt: phonetest.Ago(time.Duration(i+1) * time.Minute), Parent: &dc.AgentParent{PaneRef: dc.PaneRef{Window: lead}}})
		}
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	}
	ask := func(then ...func(*phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			starts(a, b)
			for _, fn := range then {
				fn(b)
			}
			a.SetHome("ask")
		}
	}
	tasks := func(a *phone.App, b *phonetest.Backend) {
		starts(a, b)
		b.AnswerTasks()
		b.AddTeam()
		a.SetTab(phone.TabMore)
	}
	board := func(then ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			settle(tt)
			row := ""
			for _, i := range tt.AccessAll() {
				if strings.HasPrefix(i.Name, "Board, ") {
					row = i.Name
				}
			}
			reach(row)(tt)
			settle(tt)
			for _, n := range then {
				if _, ok := tt.AccessNamed(n); ok {
					steps(n)(tt)
				}
			}
		}
	}
	plain := func(_ *phone.App, b *phonetest.Backend) {
		b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "build"}, {ID: "w2", DisplayName: "logs"}}
	}
	commands := func(a *phone.App, b *phonetest.Backend) {
		plain(a, b)
		a.SetTab(phone.TabTerminal)
	}
	empty := func(_ *phone.App, b *phonetest.Backend) { b.Machines = nil }
	return append(slices.Concat(talkShots(), machineShots(), tailShots(), settingShots(), reviewShots(), previewShots()), []shot{
		{name: "home"},
		{name: "home-ask", prep: ask()},
		{name: "home-ask-text", prep: ask(), act: write("Home", "Describe the work", "Limit the login route to 5 tries a minute. Show the wait time on the page.")},
		{name: "home-ask-keyboard", prep: ask(), act: func(tt *ui.Tester) {
			write("Home", "Describe the work", "Limit the login route to 5 tries a minute.")(tt)
			tt.SetInsets(62, 0, 336, 0)
		}},
		{name: "home-ask-folder", prep: ask(), act: steps("Folder: web on devbox")},
		{name: "home-ask-agent", prep: ask(), act: steps("Agent: Claude")},
		{name: "home-ask-copy", prep: ask(), kept: `{"Machine":"build-01","By":{"build-01":{"Harness":"codex","Folder":"/srv/infra-with-a-long-name","Copy":true}}}`},
		{name: "home-ask-denied", prep: ask(func(b *phonetest.Backend) {
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false}, Table: "[hosts.my-phone]"}
		})},
		{name: "home-ask-thirty", prep: ask(func(b *phonetest.Backend) {
			m := &b.Machines[0]
			for i := range 25 {
				m.State.Agents = append(m.State.Agents, dc.Agent{Window: "x" + strconv.Itoa(i), Session: "batch", Name: "worker-" + strconv.Itoa(i+1), Harness: "claude-code", State: dc.AgentWorking, StateAt: phonetest.Ago(time.Duration(i) * time.Minute)})
			}
			m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
		})},
		{name: "home-team", prep: func(_ *phone.App, b *phonetest.Backend) { team(b) }},
		{name: "home-team-open", prep: func(_ *phone.App, b *phonetest.Backend) { team(b) }, act: func(tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 180, Y: 400}, 0, 260)
			settle(tt)
			click("6 agents, 6 at work")(tt)
			settle(tt)
		}},
		{name: "home-ask-one", prep: ask(func(b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			m := &b.Machines[0]
			m.State.Agents, m.State.Items = m.State.Agents[2:3], nil
			m.State.Inbox = appui.BuildInbox(m.State.Agents, nil)
		})},
		{name: "home-ask-lost", prep: ask(func(b *phonetest.Backend) {
			for i := range b.Machines {
				b.Machines[i] = phonetest.Down(b.Machines[i])
			}
		})},
		{name: "home-projects", prep: homeAs("projects")},
		{name: "home-projects-questions", prep: homeAs("projects"), act: click("2 need you")},
		{name: "home-projects-idle", prep: func(a *phone.App, b *phonetest.Backend) { agentsOnly(b, 0); a.SetHome("projects") }},
		{name: "home-projects-one", prep: func(a *phone.App, b *phonetest.Backend) { agentsOnly(b, 1); a.SetHome("projects") }},
		{name: "home-projects-thirty", prep: func(a *phone.App, b *phonetest.Backend) { agentsOnly(b, 30); a.SetHome("projects") }},
		{name: "home-switch", act: steps("Change the look of Home")},
		{name: "home-none", hooks: func(h *phone.Hooks) { h.Scan = lens }, prep: func(_ *phone.App, b *phonetest.Backend) { b.Machines = nil }},
		{name: "home-away", prep: func(_ *phone.App, b *phonetest.Backend) {
			b.Machines[2] = phonetest.Down(b.Machines[2])
			b.Machines[2].Seen = phonetest.Now.Add(-40 * time.Minute)
		}},
		{name: "quiet-settings", asked: true, act: reach("More", "Settings", "Notifications")},
		{name: "quiet-muted", asked: true, act: func(tt *ui.Tester) {
			more(tt)
			press(tt, "dark-mode, ")
			reach("Mute this agent", "More", "Settings", "Notifications")(tt)
		}},
		{name: "quiet-menu", act: func(tt *ui.Tester) {
			more(tt)
			press(tt, "dark-mode, ")
		}},
		{name: "quiet-waiting", prep: func(_ *phone.App, b *phonetest.Backend) {
			m := &b.Machines[0]
			m.State.Agents[0].State, m.State.Agents[1].State = dc.AgentIdle, dc.AgentIdle
			m.State.Items = []dc.AttentionItem{{ID: "q1", Kind: dc.AttentionQuestion, Session: "api", Window: "w6", Name: "rate-limits", Harness: "claude-code", Summary: "your draft is in the prompt box", Since: phonetest.Ago(time.Minute)}}
			m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
		}, act: more},
		{name: "home-away-many", prep: hosts(12, false)},
		{name: "home-away-sheet", prep: hosts(12, false), act: click("12 machines not connected")},
		{name: "home-notice", act: func(tt *ui.Tester) { notice() }},
		{name: "new", prep: starts, act: steps("New")},
		{name: "new-text", prep: starts, act: func(tt *ui.Tester) {
			write("New", "What do you need done?", "Limit the login route to 5 tries a minute. Show the wait time on the page, as in the picture.", "Add pictures or files", "Photos")(tt)
			middle := ui.Point{X: 375, Y: 450}
			tt.Scroll(middle, 0, 2000)
			settle(tt)
			steps("Work on a copy")(tt)
			tt.Scroll(middle, 0, -2000)
			settle(tt)
		}},
		{name: "new-keyboard", prep: starts, act: func(tt *ui.Tester) {
			write("New", "What do you need done?", "Find out why uploads run twice. Add a test for a lost reply, then fix it.")(tt)
			keyboard()
			settle(tt)
		}},
		{name: "new-keyboard-agent", prep: starts, act: func(tt *ui.Tester) {
			click("New")(tt)
			settle(tt)
			keyboard()
			settle(tt)
			click("Agent: Claude")(tt)
			settle(tt)
		}},
		{name: "new-keyboard-more", prep: starts, act: func(tt *ui.Tester) {
			click("New")(tt)
			settle(tt)
			keyboard()
			settle(tt)
			click("More")(tt)
			settle(tt)
		}},
		{name: "new-lost", prep: starts, act: func(tt *ui.Tester) {
			write("New", "What do you need done?", "Find out why uploads run twice.")(tt)
			settle(tt)
			away()
			settle(tt)
		}},
		{name: "new-folder", prep: starts, act: steps("New", "Another folder")},
		{name: "new-browse", prep: starts, act: steps("New", "Another folder", "All folders on devbox", "src")},
		{name: "new-denied", prep: func(a *phone.App, b *phonetest.Backend) {
			starts(a, b)
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false}, Table: "[hosts.my-phone]"}
		}, act: write("New", "What do you need done?", "Update the packages")},
		{name: "new-allow", prep: func(a *phone.App, b *phonetest.Backend) {
			starts(a, b)
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false}, Table: "[hosts.my-phone]"}
		}, act: write("New", "What do you need done?", "Update the packages", "How to allow")},
		{name: "new-away", prep: func(a *phone.App, b *phonetest.Backend) {
			for i := range b.Machines {
				b.Machines[i] = phonetest.Down(b.Machines[i])
				b.Machines[i].Seen = phonetest.Now.Add(-time.Duration(i*i*8) * time.Hour)
			}
		}, act: steps("New")},
		{name: "new-none", prep: func(a *phone.App, b *phonetest.Backend) {
			starts(a, b)
			has := b.On["agent-readiness"]
			b.On["agent-readiness"] = func(m string, p map[string]any) (any, error) {
				if m == "devbox" {
					return map[string]any{}, nil
				}
				return has(m, p)
			}
		}, act: steps("New")},
		{name: "new-none-many", prep: func(a *phone.App, b *phonetest.Backend) {
			starts(a, b)
			hosts(12, true)(a, b)
			has := b.On["agent-readiness"]
			b.On["agent-readiness"] = func(m string, p map[string]any) (any, error) {
				if m == "devbox" {
					return map[string]any{}, nil
				}
				return has(m, p)
			}
		}, act: steps("New")},
		{name: "more-many", prep: hosts(12, true), act: steps("More")},
		{name: "new-path", prep: starts, act: func(tt *ui.Tester) {
			steps("New", "Another folder")(tt)
			_ = tt.Focus("Find a folder or a path")
			tt.Type("~/work/shop")
		}},
		{name: "new-started", prep: starts, act: write("New", "What do you need done?", "Limit the login route to 5 tries a minute.", "Work on a copy", "Start")},
		{name: "board", prep: tasks, act: board()},
		{name: "board-todo", prep: tasks, act: board("To do, 2")},
		{name: "board-work", prep: tasks, act: board("At work, 2")},
		{name: "board-done", prep: tasks, act: board("Finished, 2")},
		{name: "board-card", prep: tasks, act: board("More for Refresh the login before it ends")},
		{name: "board-start", prep: tasks, kept: `{"Machine":"devbox","By":{"devbox":{"Harness":"claude-code","Folder":"/home/me/src/web","Copy":true}}}`, act: board("To do, 2", "More for Add a dark mode to the settings page")},
		{name: "board-locked", prep: func(a *phone.App, b *phonetest.Backend) {
			tasks(a, b)
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false, "write": false}, Table: "[hosts.my-phone]"}
		}, act: board()},
		{name: "board-locked-card", prep: func(a *phone.App, b *phonetest.Backend) {
			tasks(a, b)
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false, "write": false}, Table: "[hosts.my-phone]"}
		}, act: board("More for Refresh the login before it ends")},
		{name: "board-team", prep: tasks, act: board("Show: All", "auth-refresh, and its agents", "auth-refresh and its agents")},
		{name: "board-add", prep: tasks, act: board("To do, 2", "Add a card")},
		{name: "board-no-project", prep: func(a *phone.App, b *phonetest.Backend) {
			tasks(a, b)
			b.Tasks = map[string][]dc.Task{}
			b.Machines = b.Machines[:1]
			b.Machines[0].State = appui.State{Up: true, Sessions: []dc.SessionRow{}}
		}, act: board("Add a card")},
		{name: "board-show", prep: tasks, act: board("Show: All")},
		{name: "board-none", prep: func(a *phone.App, b *phonetest.Backend) { tasks(a, b); b.Tasks = nil }, act: board()},
		{name: "board-away-many", prep: func(a *phone.App, b *phonetest.Backend) {
			tasks(a, b)
			hosts(12, false)(a, b)
		}, act: board()},
		{name: "board-away", prep: func(a *phone.App, b *phonetest.Backend) {
			tasks(a, b)
			b.Machines[2] = phonetest.Down(b.Machines[2])
			b.ChangeTask("devbox", "t5", func(c *dc.Task) {
				c.Title = "Fix the upload test that fails now and then on the build machine, and say in the notes which of the four retries is the one that hides it"
				c.Session = "billing-service-with-a-long-name"
				c.Project = ""
			})
		}, act: board("At work, 3")},
		{name: "board-hold", prep: tasks, act: func(tt *ui.Tester) {
			board()(tt)
			if i, ok := tt.AccessNamed("More for Fix the upload test that fails now and then"); ok {
				hold(i.Bounds.X-60, i.Bounds.Y+20)(tt)
				settle(tt)
			}
		}},
		{name: "board-carry", prep: tasks, act: func(tt *ui.Tester) {
			board("To do, 2")(tt)
			carry(tt, "Add a dark mode to the settings page", "At work")
		}},
		{name: "projects", prep: tab(phone.TabProjects)},
		{name: "projects-none", prep: func(a *phone.App, b *phonetest.Backend) { b.Machines = nil; a.SetTab(phone.TabProjects) }},
		{name: "projects-empty", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			b.Machines[0].State = appui.State{Up: true}
			a.SetTab(phone.TabProjects)
		}},
		{name: "projects-away", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[0] = phonetest.Down(b.Machines[0])
			b.Machines[0].Seen = phonetest.Now.Add(-12 * time.Minute)
			a.SetTab(phone.TabProjects)
		}},
		{name: "projects-long", prep: func(a *phone.App, b *phonetest.Backend) {
			long(b)
			a.SetTab(phone.TabProjects)
		}},
		{name: "projects-new", prep: tab(phone.TabProjects), act: func(tt *ui.Tester) {
			click("New project")(tt)
		}},
		{name: "projects-menu", prep: tab(phone.TabProjects), act: click("Menu of web, devbox · ~/src/web")},
		{name: "start-choice", choose: true, prep: empty},
		{name: "only-connect", onlyTerminals: true, prep: empty},
		{name: "only-home", onlyTerminals: true, prep: plain},
		{name: "only-empty", onlyTerminals: true, prep: func(a *phone.App, b *phonetest.Backend) {
			plain(a, b)
			b.Machines = b.Machines[:1]
			b.Machines[0].State.Sessions = nil
		}},
		{name: "machine-terminals", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			b.Machines[0].State.AgentsDisabled = true
			b.Panes = []dc.WindowRow{
				{ID: "w1", DisplayName: "Claude", Harness: "claude-code", Foreground: "claude", Cwd: "/src/web"},
				{ID: "w2", DisplayName: "Codex", Harness: "codex", CustomName: "build"},
			}
			a.SetTab(phone.TabTerminal)
		}},
		{name: "only-keys", onlyTerminals: true, keys: phone.KeyBarAlways, prep: commands},
		{name: "only-actions", onlyTerminals: true, keys: phone.KeyBarAlways, prep: commands, act: click("Actions")},
		{name: "only-next", onlyTerminals: true, keys: phone.KeyBarAlways, prep: commands, act: func(tt *ui.Tester) {
			if _, ok := tt.AccessNamed("Next key page"); ok {
				click("Next key page")(tt)
			}
		}},
		{name: "terminal", prep: tab(phone.TabTerminal)},
		{name: "pane", prep: pane("web")},
		{name: "pane-select", prep: pane("web"), act: func(tt *ui.Tester) {
			term, _ := tt.AccessNamed("Terminal auth-refresh")
			hold(term.Bounds.X+120, 302)(tt)
		}},
		{name: "pane-paste", prep: pane("web"), act: hold(300, 270)},
		{name: "pane-lost", prep: pane("refresh the tokens before they expire and keep the scopes", lost)},
		{name: "terminal-lost", prep: func(a *phone.App, b *phonetest.Backend) { lost(b); a.SetTab(phone.TabTerminal) }},
		{name: "terminal-long", prep: func(a *phone.App, b *phonetest.Backend) { long(b); a.SetTab(phone.TabTerminal) }},
		{name: "terminal-shell", prep: func(a *phone.App, b *phonetest.Backend) { shell(b); a.SetTab(phone.TabTerminal) }},
		{name: "terminal-none", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Panes = []dc.WindowRow{}
			a.SetTab(phone.TabTerminal)
		}},
		{name: "terminal-new", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			b.Machines[0].State = appui.State{Up: true}
			a.SetTab(phone.TabTerminal)
		}},
		{name: "terminal-away", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[0] = phonetest.Down(b.Machines[0])
			b.Fail = phonetest.ErrOffline
			a.SetTab(phone.TabTerminal)
		}},
		{name: "terminal-look", prep: func(a *phone.App, b *phonetest.Backend) { looks(b); a.SetTab(phone.TabTerminal) }, act: projectMenu},
		{name: "terminal-look-pane", prep: func(a *phone.App, b *phonetest.Backend) { looks(b); a.SetTab(phone.TabTerminal) }, act: paneMenu},
		{name: "projects-look", prep: func(a *phone.App, b *phonetest.Backend) { looks(b); a.SetTab(phone.TabProjects) }, act: click("Menu of web, devbox · ~/src/web")},
		{name: "terminal-many", prep: func(a *phone.App, b *phonetest.Backend) { many(b); a.SetTab(phone.TabTerminal) }},
		{name: "terminal-menu", prep: tab(phone.TabTerminal), act: projectMenu},
		{name: "terminal-pane-menu", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Tree = &phone.Tree{Ratio: 0.5, A: &phone.Tree{Pane: "w2"}, B: &phone.Tree{Pane: "w1"}}
			a.SetTab(phone.TabTerminal)
		}, act: paneMenu},
		{name: "terminal-sessions", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[2] = phonetest.Down(b.Machines[2])
			a.SetTab(phone.TabTerminal)
		}, act: click("Other terminals, web")},
		{name: "terminal-move", prep: tab(phone.TabTerminal), act: func(tt *ui.Tester) {
			name := "Menu of auth-refresh"
			if _, ok := tt.AccessNamed(name); !ok {
				name = "Pane menu"
			}
			click(name)(tt)
			tt.Advance(time.Second)
			click("Move the pane")(tt)
		}},
		{name: "terminal-drag", prep: func(a *phone.App, b *phonetest.Backend) { many(b); a.SetTab(phone.TabTerminal) }, act: func(tt *ui.Tester) {
			tt.Advance(time.Second)
			from, ok := tt.AccessNamed("Menu of auth-refresh")
			to, _ := tt.AccessNamed("Terminal npm run dev")
			if !ok {
				return
			}
			at := ui.Point{X: from.Bounds.X + 60, Y: from.Bounds.Y + 20}
			end := ui.Point{X: to.Bounds.X + to.Bounds.W/2, Y: to.Bounds.Y + to.Bounds.H - 15}
			tt.FingerDown(at)
			for i := range 8 {
				k := float32(i+1) / 8
				tt.FingerMove(ui.Point{X: at.X + (end.X-at.X)*k, Y: at.Y + (end.Y-at.Y)*k})
			}
		}},
		{name: "terminal-closed", prep: tab(phone.TabTerminal), act: func(tt *ui.Tester) {
			if _, ok := tt.AccessNamed("Close shell"); !ok {
				click("shell")(tt)
				tt.Advance(300 * time.Millisecond)
			}
			click("Close shell")(tt)
		}},
		{name: "terminal-close-ask", prep: tab(phone.TabTerminal), act: click("Close auth-refresh")},
		{name: "pane-tray", keys: phone.KeyBarAlways, prep: agent, act: click("Actions")},
		{name: "pane-prefix", keys: phone.KeyBarAlways, prep: agent, act: func(tt *ui.Tester) {
			click("Actions")(tt)
			tt.Advance(300 * time.Millisecond)
			click("Prefix")(tt)
			time.Sleep(50 * time.Millisecond)
		}},
		{name: "pane-typing", prep: agent, act: func(tt *ui.Tester) {
			keyboard()
			tt.Advance(300 * time.Millisecond)
			click("Ctrl")(tt)
			click("Ctrl")(tt)
		}},
		{name: "pane-menu", prep: agent, act: paneMenu},
		{name: "pane-tray-typing", prep: agent, act: func(tt *ui.Tester) {
			keyboard()
			tt.Advance(300 * time.Millisecond)
			click("Actions")(tt)
		}},
		{name: "pane-keys-more", prep: agent, act: func(tt *ui.Tester) {
			keyboard()
			tt.Advance(300 * time.Millisecond)
			phonetest.Reach(tt, "Home", func(d time.Duration) { tt.Advance(d) })
		}},
		{name: "pane-keys-ctrl", prep: agent, act: func(tt *ui.Tester) {
			keyboard()
			tt.Advance(300 * time.Millisecond)
			if k, ok := tt.AccessNamed("Ctrl"); ok {
				hold(k.Bounds.X+k.Bounds.W/2, k.Bounds.Y+k.Bounds.H/2)(tt)
			}
		}},
		{name: "pane-menu-view", prep: agent, act: func(tt *ui.Tester) {
			paneMenu(tt)
			tt.Advance(300 * time.Millisecond)
			click("View")(tt)
		}},
		{name: "pane-press", prep: agent, act: func(tt *ui.Tester) {
			tt.Advance(300 * time.Millisecond)
			if k, ok := tt.AccessNamed("Terminal auth-refresh"); ok {
				tt.RightClickAt(ui.Point{X: k.Bounds.X + 120, Y: k.Bounds.Y + 80})
			}
		}},
		{name: "pane-find", prep: agent, act: func(tt *ui.Tester) {
			paneMenu(tt)
			tt.Advance(300 * time.Millisecond)
			if _, ok := tt.AccessNamed("Find in pane"); ok {
				click("Find in pane")(tt)
			} else {
				click("Find")(tt)
			}
			tt.Advance(300 * time.Millisecond)
			tt.Type("the")
			tt.Advance(300 * time.Millisecond)
			click("Previous match")(tt)
		}},
		{name: "pane-unsent", prep: pane("web", func(b *phonetest.Backend) { b.PaneLate, b.PaneLateIn = 3, "w1" })},
		{name: "pane-look", prep: pane("web", func(b *phonetest.Backend) {
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"list": true, "write": false, "answer": false}}
		})},
		{name: "more", prep: tab(phone.TabMore)},
		{name: "more-away", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[2] = phonetest.Down(b.Machines[2])
			a.SetTab(phone.TabMore)
		}},
		{name: "actions", prep: tab(phone.TabMore), act: click("Search all actions")},
		{name: "files", prep: tab(phone.TabMore), act: files()},
		{name: "files-folder", prep: tab(phone.TabMore), act: files("web")},
		{name: "files-folder-moving", prep: tab(phone.TabMore), act: files("web"), files: func(f *phonetest.Files) { f.Set(phonetest.Copying()[:1]) }},
		{name: "files-menu", prep: tab(phone.TabMore), act: files("web", "More for README.md")},
		{name: "files-changed", prep: tab(phone.TabMore), act: files("web", "Changed")},
		{name: "files-empty", prep: tab(phone.TabMore), act: files("web", "docs")},
		{name: "files-find", prep: tab(phone.TabMore), act: func(tt *ui.Tester) {
			files("web", "Find a file in web")(tt)
			tt.Type("token")
			time.Sleep(300 * time.Millisecond)
		}},
		{name: "files-locked", prep: tab(phone.TabMore), act: files("infra")},
		{name: "files-away", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[0] = phonetest.Down(b.Machines[0])
			a.SetTab(phone.TabMore)
		}, files: func(f *phonetest.Files) { f.Fail = phonetest.ErrAway }, act: files("web")},
		{name: "file-code", prep: tab(phone.TabMore), act: files("web", "Changed", "token.go")},
		{name: "file-changes", prep: tab(phone.TabMore), act: files("web", "Changed", "token.go", "Changes")},
		{name: "file-removed", prep: tab(phone.TabMore), act: files("web", "Changed", "legacy.go")},
		{name: "file-page", prep: tab(phone.TabMore), act: files("web", "README.md")},
		{name: "file-picture", prep: tab(phone.TabMore), act: func(tt *ui.Tester) { files("web")(tt); more(tt); click("login-screen.png")(tt); settle(tt) }},
		{name: "file-none", prep: tab(phone.TabMore), act: func(tt *ui.Tester) { files("web")(tt); more(tt); click("seed.db")(tt); settle(tt) }},
		{name: "file-send", prep: tab(phone.TabMore), act: files("web", "README.md", "Send to an agent")},
		{name: "files-choose", prep: tab(phone.TabMore), act: files("web", "More for README.md", "Copy to a folder", "laptop")},
		{name: "transfers", prep: tab(phone.TabMore), act: func(tt *ui.Tester) { more(tt); click("Transfers")(tt) }, files: func(f *phonetest.Files) { f.Set(phonetest.Copying()) }},
		{name: "transfers-none", prep: tab(phone.TabMore), act: func(tt *ui.Tester) { more(tt); click("Transfers")(tt) }},
		{name: "home-moving", files: func(f *phonetest.Files) { f.Set(phonetest.Copying()) }},
		{name: "home-moving-ask", prep: homeAs("ask"), files: func(f *phonetest.Files) { f.Set(phonetest.Copying()) }},
		{name: "home-moving-projects", prep: homeAs("projects"), files: func(f *phonetest.Files) { f.Set(phonetest.Copying()) }},
	}...)
}

var notice, keyboard = func() {}, func() {}

func looks(b *phonetest.Backend) {
	b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false, "write": false}, Table: "[hosts.my-phone]"}
}

func many(b *phonetest.Backend) {
	b.Panes = nil
	names := []string{"auth-refresh", "Shell", "npm run dev", "go test ./...", "logs", "psql"}
	for i, n := range names {
		b.Panes = append(b.Panes, dc.WindowRow{ID: "w" + strconv.Itoa(i+1), DisplayName: n, Workspace: 1})
	}
	for i := range 2 {
		b.Panes = append(b.Panes, dc.WindowRow{ID: "z" + strconv.Itoa(i+1), DisplayName: "build " + strconv.Itoa(i+1), Workspace: 2})
	}
}

func shell(b *phonetest.Backend) {
	b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "fish", Workspace: 1}}
	b.Machines[0].State.Agents, b.Machines[0].State.Items, b.Machines[0].State.Inbox = nil, nil, appui.Inbox{}
	g := func(r rune) string { return string(r) }
	chip := func(color, icon int, word string) string {
		c := strconv.Itoa(color)
		return "\x1b[3" + c + "m" + g(0xe0b6) + "\x1b[4" + c + ";30m" + g(rune(icon)) + " \x1b[0;100m " + word + "\x1b[0;90m" + g(0xe0b4) + "\x1b[0m "
	}
	prompt := chip(4, 0xf07c, "web") + chip(2, 0xe725, "main")
	b.Screen = prompt + "\r\n\x1b[1;35m$\x1b[0m eza -l\r\n"
	for _, f := range [][3]string{{"   -", "12 Dec 13:10", "\x1b[1;34m" + g(0xf07b) + " cmd"}, {"   -", "20 Dec 09:42", "\x1b[1;34m" + g(0xf07b) + " internal"}, {"1.1k", "18 Jul 11:30", g(0xf15c) + " LICENSE"}, {" 21k", "12 Dec 13:10", "\x1b[1;33m" + g(0xf0ad) + " justfile"}, {"2.4k", "21 Dec 18:11", "\x1b[1;36m" + g(0xe627) + " go.mod"}} {
		b.Screen += "\x1b[32m" + f[0] + "  \x1b[90m" + f[1] + "  \x1b[0m" + f[2] + "\x1b[0m\r\n"
	}
	b.Screen += "\r\n" + prompt + "\r\n\x1b[1;35m$\x1b[0m go test ./...\r\n\x1b[32mok\x1b[0m  web/cmd/web        0.412s\r\n\x1b[32mok\x1b[0m  web/internal/auth  1.204s\r\n\r\n" + prompt + chip(3, 0xf252, "3s") + "\r\n\x1b[1;35m$\x1b[0m "
}

func long(b *phonetest.Backend) {
	m := &b.Machines[0]
	m.Name = "gauge-production-eu-west-worker-01"
	const session = "customer-dashboard-redesign-2026-phase-two"
	m.State.Sessions = []dc.SessionRow{{Name: session, Dir: "/home/me/src/customers/dashboard/frontend/packages/redesign"}, {Name: "quiet", Dir: "/srv/quiet"}}
	for i := range m.State.Agents {
		m.State.Agents[i].Session = session
		m.State.Agents[i].Name += "-and-the-tests-of-the-upload-queue"
	}
	for i := range m.State.Items {
		m.State.Items[i].Session = session
	}
	more := m.State.Agents[4]
	for _, w := range []string{"w20", "w21"} {
		more.Window = w
		m.State.Agents = append(m.State.Agents, more)
	}
}

func carry(tt *ui.Tester, card, over string) {
	at := func(name string) (p ui.Point) {
		for _, i := range tt.AccessAll() {
			if strings.HasPrefix(i.Name, name) && !i.Offscreen && i.Bounds.W > 0 {
				return ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H/2}
			}
		}
		log.Printf("%q does not show", name)
		return p
	}
	from, to := at(card), at(over)
	tt.FingerDown(from)
	tt.Advance(800 * time.Millisecond)
	tt.FingerMove(ui.Point{X: from.X, Y: from.Y - 20})
	tt.Advance(100 * time.Millisecond)
	tt.FingerMove(ui.Point{X: to.X, Y: to.Y + 20})
}

func sample() []byte {
	m := image.NewRGBA(image.Rect(0, 0, 240, 240))
	fill := func(x0, y0, x1, y1 int, c color.Color) {
		draw2.Draw(m, image.Rect(x0, y0, x1, y1), image.NewUniform(c), image.Point{}, draw2.Src)
	}
	fill(0, 0, 240, 240, color.RGBA{243, 244, 248, 255})
	fill(48, 50, 192, 66, color.RGBA{38, 40, 52, 255})
	fill(48, 86, 192, 112, color.White)
	fill(48, 124, 192, 150, color.RGBA{214, 69, 69, 255})
	fill(51, 127, 189, 147, color.White)
	fill(48, 166, 192, 192, color.RGBA{37, 99, 235, 255})
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

var textScale float64

func settle(tt *ui.Tester) {
	for range 6 {
		tt.Advance(400 * time.Millisecond)
		time.Sleep(15 * time.Millisecond)
	}
}

func main() {
	out := flag.String("out", "frames", "folder for the PNG files")
	only := flag.String("only", "", "draw only the frames whose name has this text")
	hard := flag.Bool("hard", false, "draw also the sizes and the states of hard.go")
	flag.Float64Var(&textScale, "text", 1, "how many times larger the device shows text")
	moves := flag.Bool("film", false, "draw the moves of the app, each as pictures at fixed times beside each other")
	cards := flag.String("cards", "", "check the question about a command in each size of tile: check, or draw to make pictures too")
	at := flag.String("size", "", "draw only phones of these sizes, such as 320x568,393x852")
	check := flag.Bool("check", false, "draw no pictures, and say what is wrong with the buttons and the menus")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	if *cards != "" {
		if n := checkCards(*out, *only, *cards == "draw"); n > 0 {
			log.Fatalf("%d faults", n)
		}
		return
	}
	if *moves {
		if err := shootFilms(*out, *only); err != nil {
			log.Fatal(err)
		}
		return
	}
	sizes, all := devices, slices.Concat(shots(), askShots(), menuShots(), walkShots())
	if *hard {
		sizes, all = append(sizes, hardDevices...), append(all, hardShots()...)
	}
	if *at != "" {
		sizes = nil
		for _, name := range strings.Split(*at, ",") {
			if i := slices.IndexFunc(devices, func(d device) bool { return d.name == name }); i >= 0 {
				sizes = append(sizes, devices[i])
				continue
			}
			d := device{name: name, insets: ui.Insets{Top: 59, Bottom: 34}}
			if _, err := fmt.Sscanf(name, "%fx%f", &d.w, &d.h); err != nil {
				log.Fatalf("%s is not a size: %v", name, err)
			}
			if d.h < 700 {
				d.insets = ui.Insets{Top: 20}
			}
			sizes = append(sizes, d)
		}
	}
	bad := 0
	for _, d := range sizes {
		for _, sh := range all {
			for _, dark := range []bool{true, false} {
				name := d.name + "-" + sh.name + map[bool]string{true: "-dark", false: "-light"}[dark]
				if !slices.ContainsFunc(strings.Split(*only, "|"), func(part string) bool { return strings.Contains(name, part) }) || *check && !dark {
					continue
				}
				path := filepath.Join(*out, name+".png")
				if *check {
					path = ""
				}
				faults, err := draw(path, d, sh, dark)
				if err != nil {
					log.Fatal(err)
				}
				for _, f := range faults {
					bad++
					fmt.Printf("%s at %v: %s\n", name, textScale, f)
				}
			}
		}
	}
	if *check && bad > 0 {
		log.Fatalf("%d faults", bad)
	}
}

func hosts(n int, up bool) func(*phone.App, *phonetest.Backend) {
	return func(_ *phone.App, b *phonetest.Backend) { b.AddMachines(n, up) }
}

func draw(path string, d device, sh shot, dark bool) ([]string, error) {
	b := phonetest.New()
	store := phonetest.NewFiles()
	h := phone.Hooks{Files: store, AskAccess: func(string, string) (string, error) { return "asked", nil }, Kept: func(name string) []byte {
		if name == "new" {
			return []byte(sh.kept)
		}
		return nil
	}}
	if sh.hooks != nil {
		sh.hooks(&h)
	}
	if d.name == halfFolded {
		b.Fold = phone.Fold{Posture: appui.Tabletop, Hinge: appui.Rect{Y: d.h / 2, W: d.w}, Separating: true}
	}
	a := phone.New(b, h, phone.Settings{OnlyTerminals: sh.onlyTerminals, ChooseMode: sh.choose, Notifications: true, FitPanes: true, NotifyAsked: sh.asked, KeyBar: sh.keys})
	a.Now = func() time.Time { return phonetest.Now }
	store.Moved = a.FilesChanged
	if sh.prep != nil {
		sh.prep(a, b)
	}
	if sh.files != nil {
		sh.files(store)
	}
	seen, stop := phonetest.WatchLabels()
	defer stop()
	page, unwatch := phonetest.WatchPage()
	defer unwatch()
	tt := ui.NewTesterWith(a.View, d.w, d.h, ui.TesterOptions{Dark: dark})
	defer tt.Close()
	low := d.insets.Bottom
	tt.SetScale(2)
	tt.SetSystemMenus(false)
	tt.SetInsets(d.insets.Top, d.insets.Right, d.insets.Bottom, d.insets.Left)
	tt.SetPreferences(ui.Preferences{TextScale: float32(textScale)})
	settle(tt)
	keyboard = func() {
		low = min(336, d.h/2)
		if d.h < 700 {
			low = 253
		}
		tt.SetInsets(d.insets.Top, d.insets.Right, low, d.insets.Left)
	}
	notice = func() { a.Toast("Allowed once for auth-refresh") }
	away = func() { b.Machines[0] = phonetest.Down(b.Machines[0]); a.Redraw() }
	if sh.act != nil {
		sh.act(tt)
	}
	settle(tt)
	in := d.insets
	in.Bottom = low
	faults := seen.Faults(tt, ui.Size{Width: d.w, Height: d.h}, in, float32(textScale))
	picture := tt.Image()
	faults = append(faults, page.Beside(tt, picture, 2)...)
	faults = append(faults, page.Faults(tt, ui.Size{Width: d.w, Height: d.h}, d.insets)...)
	if path == "" {
		return faults, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return faults, errors.Join(png.Encode(f, picture), f.Close())
}
