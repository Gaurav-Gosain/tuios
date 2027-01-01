package phone_test

import (
	"regexp"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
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
		r.pressStart("Only terminals")
		r.noAgents()
		if !saved.OnlyTerminals || saved.Notifies() || saved.AlertsFor("devbox", &r.b.Machines[0].State.Items[0]) {
			t.Errorf("still on: %+v", saved)
		}
		r.a.SetTab(phone.TabHome)
		r.until("old page opens as a terminal", func() bool { return r.b.Pane("w1") != nil })
		r.noAgents()
		r.a.SetTab(phone.TabMore)
		r.settle()
		r.sees("Show terminals and files only.")
		r.pressStart("Only terminals")
		if saved.OnlyTerminals || !saved.Notifies() || !saved.PushClosed || saved.HomeView != "projects" {
			t.Fatalf("lost preferences: %+v", saved)
		}
		r.sees("Only terminals")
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
		before := func(x, y string) bool {
			l, r := r.starts(x+",").Bounds, r.starts(y+",").Bounds
			return l.Y < r.Y || l.Y == r.Y && l.X < r.X
		}
		if !before("api", "web") || !before("infra", "tuios") {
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
		if !before("web", "api") {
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
	r.tap("Pane menu")
	r.sees("Close the pane")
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

// TestOnlyTerminalsPreview checks that only visible cards read recent output.
func TestOnlyTerminalsPreview(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		t.Run(d.name, func(t *testing.T) {
			var read asked
			r := openSet(t, d, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
				read = ask(b, "capture-pane", map[string]any{"content": "\x1b[32mbuild passed\x1b[0m\n$ "})
			})
			if d == anIPhone {
				read.none(t)
				r.tap("Show preview")
			}
			params := read.next(r)
			if params["styled"] != true || params["trim"] != true || params["lines"].(int) > 16 || params["session"] == "" {
				t.Fatal(params)
			}
			r.until("preview", func() bool { return r.HasText("build passed") })
			if d == aTablet {
				for range 3 {
					read.next(r)
				}
			}
			r.pressStart("web,")
			r.until("terminal", func() bool { return r.onScreen("Terminal build") })
			r.Advance(30 * time.Second)
			read.none(t)
			r.back()
			read.next(r)
			if d == anIPhone {
				r.tap("Hide preview")
			} else {
				r.a.SetAway(true)
				r.settle()
				for range 3 {
					read.next(r)
				}
			}
			r.Advance(30 * time.Second)
			read.none(t)
		})
	}
}

// TestOnlyTerminalsCommands checks explicit insert and run actions and the key editor.
func TestOnlyTerminalsCommands(t *testing.T) {
	var saved phone.Settings
	r := openSet(t, anIPhone, keeps(&saved), onlyTerminals(), plainPanes)
	r.a.SetTab(phone.TabTerminal)
	r.until("build", func() bool { return r.onScreen("Terminal build") })
	r.tap("Actions")
	r.tap("Commands")
	r.write("Command", "go test ./...")
	r.tap("Save")
	r.sees("go test ./...")
	p := r.b.Pane("w1")
	if p.Got() != "" {
		t.Fatal("saved command ran")
	}
	r.tap("Insert")
	if p.Got() != "go test ./..." {
		t.Fatal(p.Got())
	}
	r.tap("Actions")
	r.tap("Commands")
	r.tap("Run")
	if p.Got() != "go test ./...go test ./...\r" {
		t.Fatal(p.Got())
	}
	r.tap("Actions")
	r.tap("Key order")
	r.tap("Move Esc down")
	r.noAgents()
	if len(saved.KeyOrder) == 0 || saved.KeyOrder[0] != "send:tab" {
		t.Fatal(saved.KeyOrder)
	}
}

// TestOnlyTerminalsShortcuts checks the one-tap switch and output search.
func TestOnlyTerminalsShortcuts(t *testing.T) {
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) { b.Screen = "build passed\r\n$ " })
	r.a.SetTab(phone.TabTerminal)
	r.until("build", func() bool { return r.onScreen("Terminal build") })
	r.Key(ui.Ctrl, ui.KeyTab)
	r.until("logs", func() bool { return r.onScreen("Terminal logs") })
	for _, pane := range []string{"build", "logs"} {
		r.tap("Last pane")
		r.until(pane, func() bool { return r.onScreen("Terminal " + pane) })
	}
	r.tap("Find in pane")
	r.Type("passed")
	r.settle()
	r.sees("1 match")
	r.tap("Close the search")
	if r.b.Pane("w2").Got() != "" {
		t.Fatal("sent the search to the terminal")
	}
}

// TestOnlyTerminalsSlowPreview checks that a slow machine has no queued reads after leaving Home.
func TestOnlyTerminalsSlowPreview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reads := make(chan string, 8)
		release := make(chan struct{})
		r := openSet(t, aTablet, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			b.On = map[string]func(string, map[string]any) (any, error){"capture-pane": func(_ string, p map[string]any) (any, error) {
				reads <- p["session"].(string)
				<-release
				return map[string]any{"content": "late reply"}, nil
			}}
		})
		r.until("capture", func() bool { return len(reads) > 0 })
		r.Advance(30 * time.Second)
		r.a.SetTab(phone.TabMore)
		r.settle()
		close(release)
		synctest.Wait()
		r.Advance(time.Minute)
		if len(reads) != 1 || r.HasText("late reply") {
			t.Fatalf("received %d reads", len(reads))
		}
	})
}

// TestOnlyTerminalsCommandChanges checks saves across launches, edits and removals.
func TestOnlyTerminalsCommandChanges(t *testing.T) {
	var saved phone.Settings
	set := onlyTerminals()
	set.Commands = []string{"git status"}
	set.KeyOrder = []string{"saved_commands", "last_pane", "find_in_pane"}
	r := openSet(t, anIPhone, keeps(&saved), set, plainPanes)
	r.a.SetTab(phone.TabTerminal)
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.tap("Commands")
	r.tap("Edit git status")
	r.Type(" --short")
	r.tap("Save")
	if !slices.Equal(saved.Commands, []string{"git status --short"}) {
		t.Fatal(saved.Commands)
	}
	r.tap("Remove git status --short")
	r.tap("Remove")
	if len(saved.Commands) != 0 || r.b.Pane("w1").Got() != "" {
		t.Fatal(saved.Commands)
	}
}

// TestOnlyTerminalsAcrossSessions switches between sessions without adding a page to the stack.
func TestOnlyTerminalsAcrossSessions(t *testing.T) {
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), plainPanes)
	for _, session := range []string{"web", "api"} {
		r.pressStart(session + ",")
		r.until("active session", func() bool { return r.onScreen("Other terminals, "+session) && r.onScreen("Terminal build") })
		if session == "web" {
			r.back()
		}
	}
	for _, session := range []string{"web", "api", "web"} {
		r.tap("Last pane")
		r.until(session, func() bool { return r.onScreen("Other terminals, " + session) })
	}
	r.back()
	r.sees("Terminals")
}

// TestOnlyTerminalsPreviewFollowsPane checks the chosen pane and a pane closed on another device.
func TestOnlyTerminalsPreviewFollowsPane(t *testing.T) {
	reads := make(chan map[string]any, 12)
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) {
		b.On = map[string]func(string, map[string]any) (any, error){"capture-pane": func(_ string, p map[string]any) (any, error) {
			reads <- p
			if p["window"] == "w2" {
				return nil, &dc.VerbCallError{Code: "window_not_found"}
			}
			return map[string]any{"content": "more output"}, nil
		}}
	})
	r.pressStart("api,")
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.Key(ui.Ctrl, ui.KeyTab)
	r.until("logs", func() bool { return r.onScreen("Terminal logs") })
	r.back()
	r.tap("Show preview")
	got := asked{reads}
	if p := got.next(r); p["window"] != "w2" || p["session"] != "api" {
		t.Fatal(p)
	}
	r.Advance(6 * time.Second)
	if p := got.next(r); p["window"] != nil || p["session"] != "api" {
		t.Fatal(p)
	}
	r.shows("more output")
}

// TestOnlyTerminalsCommandsCheckAccess checks the destination again when a person taps Run.
func TestOnlyTerminalsCommandsCheckAccess(t *testing.T) {
	set := onlyTerminals()
	set.Commands = []string{"git status"}
	r := openSet(t, aTablet, phone.Hooks{}, set, plainPanes)
	r.a.SetTab(phone.TabTerminal)
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.tap("Saved commands")
	r.b.Change(func() { r.b.Machines[0].Rights.May = map[string]bool{"write": false} })
	r.a.Redraw()
	r.settle()
	r.tap("Run")
	if r.b.Pane("w1").Got() != "" {
		t.Fatal("sent after access changed")
	}
}

func TestCompactHeaderShowsActiveTab(t *testing.T) {
	d := device{"phone", 393, 852, 59, 0, 34, 0}
	names := []string{"htop", "vim", "build", "checkout", "worker", "tests", "editor", "server"}
	r := openSet(t, d, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) {
		for i, name := range names {
			b.Panes = append(b.Panes, dc.WindowRow{ID: "w" + strconv.Itoa(i+1), DisplayName: name})
		}
	})
	r.a.SetTab(phone.TabTerminal)
	r.until("first terminal", func() bool { return r.onScreen("Terminal htop") })
	r.SetInsets(d.top, 0, 312, 0)
	r.settle()
	for i, name := range names {
		if i > 0 {
			r.Key(ui.Ctrl, ui.KeyTab)
			r.settle()
		}
		tab, ok := r.AccessByRole(ui.RoleTab, name)
		if !ok || !tab.Selected {
			t.Fatalf("%s not selected", name)
		}
		left, close := r.box("Other terminals, web"), r.box("Close "+name)
		start, end := left.X+left.W, close.X-4
		if i > 0 {
			start += 20
		}
		if i < len(names)-1 {
			end -= 20
		}
		if b := tab.UnclippedBounds; b.X < start-0.01 || b.X+b.W > end+0.01 {
			t.Errorf("%s at %v outside %.1f to %.1f", name, b, start, end)
		}
	}
	r.tap("Pane menu")
	for _, name := range []string{"Last pane", "Find"} {
		if _, ok := r.AccessNamed(name); !ok {
			t.Errorf("missing %s in the pane menu", name)
		}
	}
}

func TestEmptyTerminalCopyKeepsClipboard(t *testing.T) {
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) { b.Screen = "ok  build" })
	r.a.SetTab(phone.TabTerminal)
	r.until("build", func() bool { return r.onScreen("Terminal build") })
	r.settle()
	r.SetClipboard("saved")
	term := r.b.Pane("w1").Term()
	term.SelectWord(term.PointAt(2, 0))
	if !term.HasSelection() || term.SelectedText() != "" {
		t.Fatalf("selected %q", term.SelectedText())
	}
	r.Key(ui.Ctrl|ui.Shift, ui.KeyC)
	r.settle()
	if got := r.Clipboard(); got != "saved" {
		t.Errorf("clipboard changed to %q", got)
	}
	r.hides("Copied.")
}

func TestTerminalHeaderKeepsRoomForWorkspace(t *testing.T) {
	r := openSet(t, device{w: 393, h: 852, top: 59, bottom: 34}, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) {
		plainPanes(b)
		b.Panes[0].Workspace = 1
		b.Panes[1].Workspace = 2
	})
	r.a.SetTab(phone.TabTerminal)
	r.until("build", func() bool { return r.onScreen("Terminal build") })
	r.tap("logs")
	r.until("logs", func() bool { return r.onScreen("Terminal logs") })
	r.settle()
	if b := r.box("Other terminals, web"); b.W < 150 {
		t.Errorf("no room for workspace and machine at %v", b)
	}
	for _, name := range []string{"Last pane", "Find in pane", "New pane", "Pane menu"} {
		if b := r.box(name); min(b.W, b.H) < 44 {
			t.Errorf("%s at %v", name, b)
		}
	}
}

func TestSleepingMachineKeepsItsRetryRow(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		r := openSet(t, d, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) {
			b.Machines = []phone.Machine{phonetest.Down(b.Machines[0])}
			b.Machines[0].State.Sessions = nil
		})
		before := r.box("Try again")
		if err := r.Click("Try again"); err != nil {
			t.Fatal(err)
		}
		r.b.Change(func() { r.b.Machines[0].Status.State = dc.TransportConnecting })
		r.a.Redraw()
		r.settle()
		r.sees("Connecting")
		after, ok := r.AccessByRole(ui.RoleButton, "Try again")
		if !ok || !after.Disabled || after.Bounds.Y != before.Y {
			t.Errorf("retry at %v changed while connecting: %v", before, after.Bounds)
		}
		if n := len(r.called("retry")); n != 1 {
			t.Errorf("sent %d retries", n)
		}
	}
}

func TestTerminalTabsStayPutWhileReconnecting(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		t.Run(d.name, func(t *testing.T) {
			r := openSet(t, d, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) { b.Machines = b.Machines[:1] })
			before := r.box("Terminal")
			up := r.b.Machines[0]
			for _, offline := range []bool{true, false} {
				r.b.Change(func() {
					r.b.Machines[0] = up
					if offline {
						r.b.Machines[0] = phonetest.Down(up)
					}
				})
				r.a.Redraw()
				r.settle()
				if now := r.box("Terminal"); now != before {
					t.Errorf("the Terminal tab moved from %v to %v", before, now)
				}
				if action, ok := r.AccessNamed("New terminal"); !ok || action.Disabled != offline {
					t.Errorf("offline %v, New terminal present %v, disabled %v", offline, ok, action.Disabled)
				}
			}
		})
	}
}

func TestTerminalRailDuringResume(t *testing.T) {
	r := openSet(t, aTablet, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) { plainPanes(b); b.Machines = b.Machines[:1] })
	r.a.SetTab(phone.TabTerminal)
	r.settle()
	before := r.box("Terminal")
	r.b.Change(func() { m := phonetest.Down(r.b.Machines[0]); m.State.Sessions = nil; r.b.Machines[0] = m })
	r.a.Redraw()
	r.settle()
	if now := r.box("Terminal"); now != before {
		t.Errorf("the tablet moved the tab from %v to %v before the first session list", before, now)
	}
	if action, ok := r.AccessNamed("New terminal"); !ok || !action.Disabled {
		t.Error("the New terminal button must stay disabled during resume")
	}
}

func TestTabletTitleWithFourWorkspaces(t *testing.T) {
	d := device{"tablet", 1024, 768, 24, 0, 20, 0}
	r := openSet(t, d, phone.Hooks{}, onlyTerminals(), func(b *phonetest.Backend) {
		b.Panes = nil
		for i := range 12 {
			name := "build" + strconv.Itoa(i)
			b.Panes = append(b.Panes, dc.WindowRow{ID: name, DisplayName: name, Workspace: i/3 + 1})
		}
	})
	r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "build6", Title: "build6"}, false)
	r.until("workspace list", func() bool { return r.onScreen("Workspace 3") })
	r.settle()
	if title := r.box("Other terminals, web"); title.W < 112 {
		t.Errorf("the tablet truncated the session title at %v", title)
	}
}

func TestMachineWithoutAgentsHasPlainTitles(t *testing.T) {
	for _, d := range devices {
		r := open(t, d, func(b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			b.Machines[0].State.AgentsDisabled = true
			b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: "Claude", Harness: "claude-code", Foreground: "claude", Cwd: "/src/web"}, {ID: "w2", DisplayName: "Codex", Harness: "codex", CustomName: "build"}}
		})
		r.a.SetTab(phone.TabTerminal)
		r.until("pane from the folder", func() bool { return r.onScreen("Terminal web") })
		r.settle()
		r.noAgents()
		r.sees("build")
	}
}

func TestTerminalSettingsWithoutMessages(t *testing.T) {
	r := openSet(t, anIPhone, phone.Hooks{Speech: &phone.Speech{}}, onlyTerminals(), plainPanes)
	r.settings()
	r.hides("Dictation")
	r.hides("Show the read aloud button")
	r.noAgents()
}
