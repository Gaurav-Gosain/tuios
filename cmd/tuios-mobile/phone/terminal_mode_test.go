package phone_test

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func onlyTerminals() phone.Settings {
	return phone.Settings{OnlyTerminals: true, Notifications: true, PushClosed: true, FitPanes: true}
}

func (r *rig) noAgents() {
	r.t.Helper()
	bad := regexp.MustCompile(`(?i)agent|claude|codex|gemini|question|approval|ask anything|inbox|live card|conversation|\bboard\b|needs you|auth-refresh|flaky-tests|billing-split`)
	words := r.Texts()
	for _, x := range r.AccessAll() {
		words = append(words, x.Name, x.Description, x.Placeholder, x.Value, x.RoleDescription)
	}
	for _, s := range words {
		if bad.MatchString(s) {
			r.t.Errorf("unexpected text %q", s)
			return
		}
	}
}

// TestOnlyTerminalsRoutes checks the screen and accessibility tree with a busy backend.
func TestOnlyTerminalsRoutes(t *testing.T) {
	pages := phone.Pages()
	pages["outbox"] = func(a *phone.App) { a.Open(phone.Route{Kind: phone.RouteOutbox}, false) }
	pages["checkpoint"] = func(a *phone.App) {
		a.Open(phone.Route{Kind: phone.RouteCheckpoint, Machine: "devbox", Session: "web", Window: "w1"}, false)
	}
	pages["followed"] = func(a *phone.App) { a.OpenFollowed(phone.AgentKey{Machine: "devbox", Session: "web", Window: "w1"}) }
	pages["alert"] = func(a *phone.App) { a.OpenAlert(*phone.BuildInbox(phonetest.New().Machines, "").Decision) }
	for _, d := range []device{anIPhone, aTablet} {
		for name, show := range pages {
			t.Run(d.name+"/"+name, func(t *testing.T) {
				r := openSet(t, d, phone.Hooks{LiveCard: true, KeepOn: func(bool) {}, PushStatus: func() string { return "Push" }}, onlyTerminals(), func(b *phonetest.Backend) {
					b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "Claude", Harness: "claude-code"}, {ID: "w2", DisplayName: "shell"}}
				})
				show(r.a)
				for range 3 {
					r.settle()
				}
				r.noAgents()
			})
		}
	}
}

// TestOnlyTerminalsChoice checks both first starts with an empty device.
func TestOnlyTerminalsChoice(t *testing.T) {
	for _, only := range []bool{true, false} {
		var saved phone.Settings
		r := openSet(t, anIPhone, keeps(&saved), phone.Settings{ChooseMode: true}, func(b *phonetest.Backend) { b.Machines = nil })
		r.sees("Terminals and agents")
		r.sees("Only terminals")
		if only {
			r.tap("Only terminals")
			r.noAgents()
		} else {
			r.tap("Terminals and agents")
		}
		r.sees("Connect a machine")
		if saved.ChooseMode || saved.OnlyTerminals != only {
			t.Fatalf("saved: %+v", saved)
		}
	}
}

// TestOnlyTerminalsSwitch checks old routes, notification preferences and restoration.
func TestOnlyTerminalsSwitch(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		var saved phone.Settings
		r := openSet(t, d, keeps(&saved), phone.Settings{HomeView: "projects", Notifications: true, PushClosed: true}, plainPanes)
		phone.Pages()["talk"](r.a)
		r.settle()
		r.settings()
		r.pressStart("Agent features")
		r.noAgents()
		if !saved.OnlyTerminals || saved.Notifies() || saved.AlertsFor("devbox", &r.b.Machines[0].State.Items[0]) {
			t.Errorf("still on: %+v", saved)
		}
		r.a.SetTab(phone.TabHome)
		r.until("old page opens as a terminal", func() bool { return r.b.Pane("w1") != nil })
		r.noAgents()
		r.a.SetTab(phone.TabMore)
		r.settle()
		r.pressStart("Only terminals")
		if saved.OnlyTerminals || !saved.Notifies() || !saved.PushClosed || saved.HomeView != "projects" {
			t.Fatalf("lost preferences: %+v", saved)
		}
		r.sees("Agent features")
		r.a.SetTab(phone.TabHome)
		r.shows("auth-refresh")
	}
}

func plainPanes(b *phonetest.Backend) {
	b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "build", Cwd: "/home/me/src/web"}, {ID: "w2", DisplayName: "logs", Cwd: "/home/me/src/web"}}
}

// TestOnlyTerminalsStates checks empty, offline, read-only and connected machines.
func TestOnlyTerminalsStates(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		for _, change := range []func(*phonetest.Backend){
			func(b *phonetest.Backend) { b.Machines = nil },
			func(b *phonetest.Backend) { b.Machines = b.Machines[:1]; b.Machines[0].State.Sessions = nil },
			allDown,
			func(b *phonetest.Backend) {
				b.Machines[0].Rights.May = map[string]bool{"write": false, "open": false, "transcripts": false}
				b.Panes = []dc.WindowRow{}
			},
		} {
			r := openSet(t, d, phone.Hooks{}, onlyTerminals(), change)
			r.noAgents()
			for _, name := range []string{"terminal", "more", "machine", "actions", "settings"} {
				phone.Pages()[name](r.a)
				r.settle()
				r.noAgents()
			}
		}
	}
}

// TestOnlyTerminalsFiles checks sharing and the web preview.
func TestOnlyTerminalsFiles(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		var web *phonetest.Web
		r := openSet(t, d, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) { web = b.AddWeb() })
		web.Hooks(&r.a.Hooks)
		r.walk("More", "Files", "web", "README.md")
		r.shows("Save to this device")
		r.noAgents()
		r.a.Incoming([]files.Taken{{Name: "log.txt", Path: "/out/log.txt", Size: 50}}, nil)
		r.shows("Another folder")
		r.noAgents()
		r.back()
		r.a.OpenPreview("devbox", "api", "w6")
		r.shows("Harbor Coffee")
		r.noAgents()
		r.tap(theShop)
		r.until("preview", func() bool { return slices.Contains(web.Calls(), "open") })
		r.settle()
		r.noAgents()
		if r.named("Comment on the page") {
			t.Error("preview offers a comment")
		}
	}
}

// TestOnlyTerminalsHome checks ordering, a single tap and the tablet layout.
func TestOnlyTerminalsHome(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		r := openSet(t, d, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
			b.Machines[0].State.Sessions[1].LastActive = 10
			b.Machines[2].State.Sessions[0].LastActive = 30
		})
		if r.starts("api,").Bounds.Y >= r.starts("web,").Bounds.Y || r.starts("infra,").Bounds.Y >= r.starts("tuios,").Bounds.Y {
			t.Fatal("sessions not ordered")
		}
		r.pressStart("web,")
		r.until("web", func() bool { return r.onScreen("Terminal build") })
		r.noAgents()
		if d == aTablet && !r.onScreen("Terminal logs") {
			t.Error("no split")
		}
		r.back()
		r.sees("Terminals")
		if r.starts("api,").Bounds.Y <= r.starts("web,").Bounds.Y {
			t.Error("last session is not first")
		}
	}
}

// TestOnlyTerminalsStart checks the first terminal on an empty machine.
func TestOnlyTerminalsStart(t *testing.T) {
	var created asked
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].State.Sessions = nil
		created = ask(b, "new-session", map[string]any{"session": "home", "window_id": "w1"}, func() {
			b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "home"}}
		})
	})
	r.tap("New terminal")
	if params := created.next(r); params["name"] != "home" {
		t.Errorf("first terminal: %v", params)
	}
	r.until("home", func() bool { return r.onScreen("Terminal build") })
	r.noAgents()
}

// TestOnlyTerminalsSwitchPanes checks the search, touch and hardware keyboard paths.
func TestOnlyTerminalsSwitchPanes(t *testing.T) {
	var saved phone.Settings
	r := openSet(t, anIPhone, keeps(&saved), onlyTerminals(), plainPanes)
	phone.Pages()["actions"](r.a)
	r.settle()
	if err := r.Focus("Search"); err != nil {
		t.Fatal(err)
	}
	r.Type("web")
	r.settle()
	r.sees("Sessions")
	r.noAgents()
	r.pressStart("web,")
	r.until("build", func() bool { return r.onScreen("Terminal build") })
	r.settle()
	p := ui.Point{X: 285, Y: 331}
	r.Touch(1, ui.TouchBegan, p)
	r.FingerDown(p)
	for range 8 {
		r.Advance(16 * time.Millisecond)
		p.X -= 22
		r.Touch(1, ui.TouchMoved, p)
		r.FingerMove(p)
	}
	r.Touch(1, ui.TouchEnded, p)
	r.FingerUp(p)
	r.until("swipe to logs", func() bool { return r.onScreen("Terminal logs") })
	r.Key(ui.Ctrl, ui.KeyTab)
	r.until("back to build", func() bool { return r.onScreen("Terminal build") })
	pane := r.b.Pane("w1")
	term := pane.Term()
	term.SelectWord(term.PointAt(2, 0))
	selected := term.SelectedText()
	r.Key(ui.Ctrl|ui.Shift, ui.KeyC)
	r.settle()
	if selected == "" || r.Clipboard() != selected {
		t.Fatalf("copied %q, selected %q", r.Clipboard(), selected)
	}
	r.Key(ui.Ctrl|ui.Shift, ui.KeyV)
	r.settle()
	if pane.Got() != selected {
		t.Fatalf("pasted %q", pane.Got())
	}
	r.Key(ui.Ctrl, ui.KeyEqual)
	r.settle()
	if saved.TerminalScale <= 1 {
		t.Errorf("text size %v", saved.TerminalScale)
	}
	r.tap("Pane menu")
	r.noAgents()
	r.tap("Close")
	r.tap("Other terminals, web")
	r.noAgents()
}

// TestOnlyTerminalsByMachine checks that disabled machines keep their terminals.
func TestOnlyTerminalsByMachine(t *testing.T) {
	r := open(t, anIPhone, plainPanes, func(b *phonetest.Backend) { b.Machines[0].State.AgentsDisabled = true })
	r.hides("auth-refresh")
	r.sees("Projects")
	phone.Pages()["talk"](r.a)
	r.until("open the terminal instead", func() bool { return r.onScreen("Terminal build") })
	r.tap("Pane menu")
	r.hides("Open the conversation")
	r.tap("Close")
	r.back()
	r.b.Change(func() {
		for i := range r.b.Machines {
			r.b.Machines[i].State.AgentsDisabled = true
		}
	})
	r.a.Redraw()
	r.settle()
	r.sees("Terminals")
	r.noAgents()
}

// TestOnlyTerminalsLandscape checks the view and terminal actions on a short screen.
func TestOnlyTerminalsLandscape(t *testing.T) {
	r := openSet(t, device{name: "side", w: 852, h: 393}, phone.Hooks{}, onlyTerminals(), plainPanes)
	r.a.SetTab(phone.TabTerminal)
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.noAgents()
	r.tap("Menu of build")
	r.noAgents()
	r.tap("Close")
	r.a.Offer("devbox", "list")
	r.settle()
	r.noAgents()
}

// TestOnlyTerminalsIdle checks requests after the app leaves a conversation.
func TestOnlyTerminalsIdle(t *testing.T) {
	r := open(t, anIPhone, plainPanes)
	phone.Pages()["talk"](r.a)
	r.shows("auth-refresh")
	r.a.Set(func(s *phone.Settings) { s.OnlyTerminals = true })
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.settle()
	before := len(r.b.Calls())
	for range 12 {
		r.Advance(5 * time.Second)
		r.a.Redraw()
		r.settle()
	}
	r.noAgents()
	background := regexp.MustCompile("^(transcript|prompt|approval|thread|list-agents|list-attention|list-tasks|agent-|list-agent|start-agent|read-agent|list-harness)")
	for _, call := range r.b.Calls()[before:] {
		if background.MatchString(call) {
			t.Errorf("unexpected request: %s", call)
		}
	}
}

// TestOnlyTerminalsPaneActions checks rename, split and close on a tablet.
func TestOnlyTerminalsPaneActions(t *testing.T) {
	var rename, split, closePane asked
	r := openSet(t, aTablet, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
		rename = ask(b, "set-window", nil, func() { b.Panes[0].DisplayName = "build-log" })
		split = ask(b, "split-window", map[string]any{"window_id": "w3", "name": "third"}, func() {
			b.Panes = append(b.Panes, dc.WindowRow{ID: "w3", DisplayName: "third"})
			b.Tree = &phone.Tree{Row: true, Ratio: 0.55, A: &phone.Tree{Pane: "w1"}, B: &phone.Tree{Ratio: 0.5, A: &phone.Tree{Pane: "w2"}, B: &phone.Tree{Pane: "w3"}}}
		})
		closePane = ask(b, "close-window", nil)
	})
	r.a.SetTab(phone.TabTerminal)
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.tap("Menu of build")
	r.tap("Rename the pane")
	r.write("Name", "-log")
	r.tap("Rename")
	if got := rename.next(r); got["window"] != "w1" || got["name"] != "build-log" {
		t.Fatal(got)
	}
	r.until("renamed", func() bool { return r.onScreen("Terminal build-log") })
	r.tap("Split logs")
	r.tap("Split down")
	if got := split.next(r); got["window"] != "w2" || got["side"] != "down" {
		t.Fatal(got)
	}
	r.until("split", func() bool { return r.onScreen("Terminal third") })
	r.noAgents()
	r.tap("Close third")
	if got := closePane.next(r); got["window"] != "w3" {
		t.Fatal(got)
	}
	r.shows("Closed third.")
	r.noAgents()
}
