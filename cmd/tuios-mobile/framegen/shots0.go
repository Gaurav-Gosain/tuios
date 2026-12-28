//go:build mygo0

// Command framegen draws the phone app's screens with fixture data at the
// sizes of design v2's frames, dark and light, through MyGo's headless
// window. It is for comparing the screens with the design frames side by
// side before a run on the emulator:
//
//	cd cmd/tuios-mobile && GOWORK=off go run ./framegen -out DIR
package main

import (
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var now = time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC)

func ago(d time.Duration) int64 { return now.Add(-d).UnixNano() }

type fixture struct {
	waitFor  chan struct{}
	machines []phone.Machine
	fold     phone.Fold
	keyboard bool
	shared   bool
	refuse   error
	long     bool
	prompt   dc.Prompt
	approval dc.Approval
	queued   []phone.Queued
	answer   error
	unsent   [2]int
	denied   error
	changes  string
	light    bool
	wide     bool
	later    time.Duration
	bare     bool
	lens     phone.CameraState
	code     string
	web      *webFixture
}

func (f *fixture) Snapshot() phone.Snapshot {
	return phone.Snapshot{Machines: f.machines, Fold: f.fold, Keyboard: f.keyboard}
}
func (f *fixture) Thread(string, string) ([]dc.Message, error) { return nil, nil }
func (f *fixture) Windows(m, s string) ([]dc.WindowRow, error) {
	if f.bare {
		return nil, nil
	}
	return []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh"}, {ID: "w2", DisplayName: "shell"}}, nil
}
func (f *fixture) Layout(string, string) (*phone.Tree, error) {
	return &phone.Tree{Row: true, Ratio: 0.58, A: &phone.Tree{Pane: "w1"}, B: &phone.Tree{Pane: "w2"}}, nil
}
func (f *fixture) SetLayout(string, string, *phone.Tree) error { return nil }
func (f *fixture) OpenPane(m, s, w string, changed func()) phone.Pane {
	screen := claudeScreen
	if f.light {
		screen = strings.NewReplacer("48;2;48;24;32m", "48;2;255;228;230m", "48;2;24;40;24m", "48;2;220;244;224m").Replace(screen)
	}
	if f.wide {
		screen = wideScreen
	}
	if w == "w2" {
		screen = shellScreen
	}
	p := &fakePane{screen: screen, shared: f.shared, unsent: f.unsent, refusal: f.denied}
	p.size(80, 24)
	return p
}
func (f *fixture) DeviceName() string                          { return "SM-X910" }
func (f *fixture) Retry(string)                                {}
func (f *fixture) Forget(string) error                         { return nil }
func (f *fixture) AskRights(string) phone.Rights               { return f.machines[0].Rights }
func (f *fixture) Mark(string, map[string]any) (string, error) { return "", nil }
func (f *fixture) Dismiss(string, string) error                { return nil }
func (f *fixture) Refresh()                                    {}
func (f *fixture) Do(string, string, map[string]any) (map[string]any, error) {
	return nil, nil
}

func (f *fixture) PublicKey() string {
	return "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleKeyForFramesOnlyNotARealKey0000 tuios-mobile"
}

type fakePane struct {
	t      *termview.Term
	screen string
	shared bool
	unsent [2]int

	refusal error
}

func (p *fakePane) size(cols, rows int) {
	if p.t == nil {
		p.t = termview.New(cols, rows, termview.Palette{}, nil)
	} else {
		p.t.Resize(cols, rows)
	}
	_, _ = p.t.Write([]byte(esc + "[H" + esc + "[2J" + p.screen))
}

func (p *fakePane) Term() *termview.Term { return p.t }
func (p *fakePane) Send([]byte)          {}
func (p *fakePane) Used()                {}
func (p *fakePane) Err() string          { return "" }
func (p *fakePane) Refusal() error       { return p.refusal }
func (p *fakePane) Unsent() (int, int)   { return p.unsent[0], p.unsent[1] }
func (p *fakePane) SendUnsent()          {}
func (p *fakePane) DropUnsent()          {}
func (p *fakePane) Closed() bool         { return false }
func (p *fakePane) Close()               {}
func (p *fakePane) Fit(cols, rows int) {
	f := p.t.Frame()
	if p.shared || cols <= 0 || (f.Cols == cols && f.Rows == rows) {
		return
	}
	p.size(cols, rows)
}

const esc = "\x1b"

var claudeScreen = strings.Join([]string{
	esc + "[32m●" + esc + "[0m " + esc + "[1mRead" + esc + "[0m(internal/auth/token.go)",
	"  " + esc + "[2m⎿  Read 96 lines" + esc + "[0m",
	esc + "[32m●" + esc + "[0m " + esc + "[1mUpdate" + esc + "[0m(internal/auth/token.go)",
	"  " + esc + "[2m⎿  Updated token.go: 6 additions, 1 removal" + esc + "[0m",
	esc + "[48;2;48;24;32m  42 " + esc + "[31m-  return time.Now().Before(t.ExpiresAt)" + esc + "[0m",
	esc + "[48;2;24;40;24m  42 " + esc + "[32m+  return !t.ExpiresWithin(refreshSkew) " + esc + "[0m",
	"",
	"● The check used < and not <=, so a token at",
	"  exactly 29 s never refreshed. Running the",
	"  auth tests now.",
	"",
	esc + "[33m╭──────────────────────────────────────────╮" + esc + "[0m",
	esc + "[33m│" + esc + "[0m " + esc + "[1mBash command" + esc + "[0m                             " + esc + "[33m│" + esc + "[0m",
	esc + "[33m│" + esc + "[0m   go test ./internal/auth/... -run       " + esc + "[33m│" + esc + "[0m",
	esc + "[33m│" + esc + "[0m     Refresh -count=1                     " + esc + "[33m│" + esc + "[0m",
	esc + "[33m│" + esc + "[0m Do you want to proceed?                  " + esc + "[33m│" + esc + "[0m",
	esc + "[33m│" + esc + "[0m " + esc + "[36m❯ 1. Yes" + esc + "[0m                                 " + esc + "[33m│" + esc + "[0m",
	esc + "[33m│" + esc + "[0m   2. No, and tell Claude what to do      " + esc + "[33m│" + esc + "[0m",
	esc + "[33m╰──────────────────────────────────────────╯" + esc + "[0m",
}, "\r\n")

var shellScreen = strings.Join([]string{
	esc + "[34m~/src/web" + esc + "[0m " + esc + "[35mmain" + esc + "[0m",
	"$ git status --short",
	" M internal/auth/token.go",
	" M internal/auth/token_test.go",
	esc + "[34m~/src/web" + esc + "[0m " + esc + "[35mmain" + esc + "[0m",
	"$ ",
}, "\r\n")

func fixtures() *fixture {
	agents := []dc.Agent{
		{Window: "w1", Session: "web", Name: "auth-refresh", Harness: "claude-code", State: dc.AgentNeedsInput, StateAt: ago(40 * time.Second), Cwd: "/home/me/src/web"},
		{Window: "w3", Session: "api", Name: "flaky-tests", Harness: "codex", State: dc.AgentNeedsInput, StateAt: ago(2 * time.Minute)},
		{Window: "w4", Session: "api", Name: "billing-split", Harness: "claude-code", State: dc.AgentWorking, StateAt: ago(4*time.Minute + 12*time.Second), Message: "Editing internal/billing/split.go"},
		{Window: "w5", Session: "web", Name: "dark-mode", Harness: "codex", State: "done", FinishedUnread: true, StateAt: ago(18 * time.Minute), Meta: map[string]any{"prompt": "Add a dark mode switch to the settings page and keep the choice after a reload."}},
		{Window: "w6", Session: "api", Name: "rate-limits", Harness: "claude-code", State: dc.AgentIdle, StateAt: ago(3 * time.Hour), Meta: map[string]any{"prompt": "Explain how the rate limiter counts retries."}},
	}
	items := []dc.AttentionItem{
		{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Harness: "claude-code", Name: "auth-refresh",
			Summary: "approve Bash: go test ./internal/auth/... -run Refresh -count=1", RequestID: "r1", Options: []string{"once", "always", "deny"},
			AlwaysScope: []string{"Bash(go test:*)"}, Since: ago(40 * time.Second)},
		{ID: "a2", Kind: dc.AttentionQuestion, Session: "api", Window: "w3", Harness: "codex", Name: "flaky-tests",
			Summary: "Quarantine TestUploadRetry, or fix the race in the upload queue?", Since: ago(2 * time.Minute)},
	}
	devbox := phone.Machine{Name: "devbox", Addrs: []string{"devbox:22"}, Addr: "devbox:7420", Via: "tuios://", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected, tuios v0.14.0, 12 ms"}}
	devbox.State = appui.State{Agents: agents, Items: items, Sessions: []dc.SessionRow{{Name: "web", Dir: "/home/me/src/web"}, {Name: "api", Dir: "/home/me/src/api"}}, Up: true}
	devbox.State.Inbox = appui.BuildInbox(devbox.State.Agents, devbox.State.Items)

	laptop := phone.Machine{Name: "laptop", Addrs: []string{"192.168.1.20:22", "laptop.example.ts.net:22"}, Addr: "192.168.1.20:22", Via: "SSH", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected over SSH, 31 ms"}}
	lagents := []dc.Agent{{Window: "w9", Session: "tuios", Name: "docs-sync", Harness: "gemini", State: dc.AgentWorking, StateAt: ago(65 * time.Second), Message: "Reading cmd/tuios/flags.go"}}
	laptop.State = appui.State{Agents: lagents, Sessions: []dc.SessionRow{{Name: "tuios", Dir: "/home/me/dev/tuios"}}, Up: true}
	laptop.State.Inbox = appui.BuildInbox(lagents, nil)

	build := phone.Machine{Name: "build-01", Addrs: []string{"build-01:22"}, Addr: "build-01:22", Via: "SSH", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected over SSH, 48 ms"}}
	bagents := []dc.Agent{{Window: "w7", Session: "infra", Name: "migrations", Harness: "claude-code", State: dc.AgentErrored, StateAt: ago(6 * time.Minute), Reason: "relation users_v2 already exists"}}
	build.State = appui.State{Agents: bagents, Sessions: []dc.SessionRow{{Name: "infra", Dir: "/srv/infra"}}, Up: true}
	build.State.Inbox = appui.BuildInbox(bagents, nil)
	return &fixture{machines: []phone.Machine{devbox, laptop, build}, web: webServers()}
}

func lookOnly(f *fixture) {
	may := map[string]bool{"list": true, "mail": true}
	for _, name := range []string{"write", "open", "respond", "files", "preview", "transcripts"} {
		may[name] = false
	}
	for i := range f.machines {
		f.machines[i].Rights = phone.Rights{May: may, Table: "[hosts.phone]"}
	}
}

func noWrite() error {
	return &dc.VerbCallError{Code: "forbidden", Message: "this device may not type in panes", Hint: &dc.VerbHint{Missing: []string{"write"}, Table: "[hosts.phone]"}}
}

func offline(m phone.Machine) phone.Machine {
	m.Via, m.Addr, m.State.Up = "", "", false
	m.Status = dc.TransportStatus{State: dc.TransportDown, Text: "Not connected"}
	m.Advice = "Turn on Tailscale on this device, or join the same Wi-Fi network as laptop."
	return m
}

type shot struct {
	keep func(string, []byte) error
	name string
	w, h int
	fold phone.Fold
	prep func(a *phone.App, f *fixture)
	act  func(tt *ui.Tester)
	kept map[string]string
	zoom float32
}

func main() {
	out := flag.String("out", "frames", "folder for the PNG files")
	only := flag.String("only", "", "draw only the frames whose name has this text")
	keepOn := flag.Bool("keep-going", false, "draw the frame also when a button that it taps does not show")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	pane := func(a *phone.App, f *fixture) {
		a.Open(phone.Route{Kind: 0, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	}
	look := func(then func(*phone.App, *fixture)) func(*phone.App, *fixture) {
		return func(a *phone.App, f *fixture) {
			lookOnly(f)
			then(a, f)
		}
	}
	denied := func(a *phone.App, f *fixture) {
		f.denied = noWrite()
		pane(a, f)
	}
	talk := func(window string) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "web", window) }
	}
	cut := func() {}
	click := func(tt *ui.Tester, name string) {
		if err := tt.Click(name); err != nil {
			if *keepOn {
				log.Print(err)
				return
			}
			log.Fatal(err)
		}
		tt.Frame()
	}
	machine := func(a *phone.App, f *fixture) {
		a.SetTab(phone.TabMachines)
		a.Open(phone.Route{Kind: 5, Machine: "laptop", Title: "laptop"}, false)
	}
	down := func(a *phone.App, f *fixture) {
		f.machines[1] = offline(f.machines[1])
		machine(a, f)
	}
	shots := []shot{
		{name: "phone-inbox", w: 393, h: 852},
		{name: "phone-inbox-search", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.Search("api") }},
		{name: "phone-inbox-nomatch", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.Search("deploy") }},
		{name: "phone-inbox-one-machine", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.machines = f.machines[:1] }},
		{name: "phone-approve", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			in := phone.BuildInbox(f.machines, "")
			a.OpenItem(*in.Decision)
		}},
		{name: "phone-pane", w: 393, h: 852, prep: pane},
		{name: "phone-pane-shared", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.shared = true
			pane(a, f)
		}},
		{name: "phone-look-inbox", w: 393, h: 852, prep: look(func(*phone.App, *fixture) {})},
		{name: "phone-look-pane", w: 393, h: 852, prep: look(pane)},
		{name: "phone-look-talk", w: 393, h: 852, prep: look(talk("w1"))},
		{name: "phone-look-question", w: 393, h: 852, prep: look(func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "api", "w3") })},
		{name: "phone-look-approve", w: 393, h: 852, prep: look(func(a *phone.App, f *fixture) { a.OpenItem(*phone.BuildInbox(f.machines, "").Decision) })},
		{name: "phone-look-sessions", w: 393, h: 852, prep: look(func(a *phone.App, f *fixture) { a.SetTab(phone.TabSessions) })},
		{name: "phone-look-machine", w: 393, h: 852, prep: look(machine)},
		{name: "tablet-look-pane", w: 1280, h: 800, prep: look(pane)},
		{name: "tablet-look-machine", w: 1280, h: 800, prep: look(machine)},
		{name: "phone-pane-denied", w: 393, h: 852, prep: denied},
		{name: "phone-pane-allow", w: 393, h: 852, prep: denied, act: func(tt *ui.Tester) { click(tt, "How to allow") }},
		{name: "tablet-pane-denied", w: 1280, h: 800, prep: denied},
		{name: "tablet-pane-allow", w: 1280, h: 800, prep: denied, act: func(tt *ui.Tester) { click(tt, "How to allow") }},
		{name: "phone-sessions", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.SetTab(phone.TabSessions) }},
		{name: "phone-agents", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.SetTab(phone.TabAgents) }},
		{name: "phone-agents-none", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			for i := range f.machines {
				f.machines[i].State = appui.State{Up: true}
			}
			a.SetTab(phone.TabAgents)
		}},
		{name: "phone-talk", w: 393, h: 852, prep: talk("w1")},
		{name: "phone-talk-working", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "api", "w4") }},
		{name: "phone-talk-question", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "api", "w3") }},
		{name: "phone-talk-empty", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "web", "w5") }},
		{name: "phone-talk-refused", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.refuse = noGrant()
			a.OpenAgent("devbox", "web", "w5")
		}},
		{name: "phone-talk-missing", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.refuse = noTranscript()
			a.OpenAgent("devbox", "web", "w5")
		}},
		{name: "phone-agents-search", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			a.SetTab(phone.TabAgents)
		}, act: func(tt *ui.Tester) {
			click(tt, "Search")
			tt.Type("api")
		}},
		{name: "phone-agents-end", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.machines[1].Status.State = dc.TransportDown
			a.SetTab(phone.TabAgents)
		}, act: func(tt *ui.Tester) { tt.Wheel(196, 500, 0, 2000) }},
		{name: "phone-talk-scrolled", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.long = true
			talk("w1")(a, f)
		}, act: func(tt *ui.Tester) { tt.Wheel(196, 300, 0, -330) }},
		{name: "phone-talk-open", w: 393, h: 852, prep: talk("w1"), act: func(tt *ui.Tester) { click(tt, "Edited internal/auth/token.go") }},
		{name: "phone-talk-steps", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "api", "w4") }, act: func(tt *ui.Tester) {
			click(tt, "Ran 2 commands and read 1 file")
			click(tt, "Bash go build ./...")
		}},
		{name: "phone-talk-keyboard", w: 393, h: 852, prep: talk("w1"), act: func(tt *ui.Tester) {
			tt.ClickAt(150, 780)
			tt.SetInsets(24, 0, 300, 0)
			tt.Type("Also check the refresh token.\nKeep the test short.")
		}},
		{name: "phone-talk-offline", w: 393, h: 852, prep: talk("w1"), act: func(tt *ui.Tester) { cut() }},
		{name: "phone-machines", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.SetTab(phone.TabMachines) }},
		{name: "phone-add", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			a.SetTab(phone.TabMachines)
			a.Open(phone.Route{Kind: 4}, false)
		}},
		{name: "phone-machine", w: 393, h: 852, prep: machine},
		{name: "phone-machine-down", w: 393, h: 852, prep: down},
		{name: "phone-machines-down", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.machines[1] = offline(f.machines[1])
			a.SetTab(phone.TabMachines)
		}},
		{name: "tablet-machine-down", w: 1280, h: 800, prep: down},
		{name: "tablet-settings", w: 1280, h: 800, prep: func(a *phone.App, f *fixture) { a.SetTab(phone.TabSettings) }},
		{name: "phone-settings", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { a.SetTab(phone.TabSettings) }},
		{name: "phone-landscape", w: 852, h: 393, prep: pane},
		{name: "fold-open", w: 841, h: 701, prep: pane},
		{name: "fold-book", w: 841, h: 701, fold: phone.Fold{Posture: appui.Book, Hinge: appui.Rect{X: 420.5, Y: 0, W: 0, H: 701}, Separating: true}, prep: pane},
		{name: "fold-tabletop", w: 701, h: 841, fold: phone.Fold{Posture: appui.Tabletop, Hinge: appui.Rect{X: 0, Y: 420.5, W: 701, H: 0}, Separating: true}, prep: pane},
		{name: "tablet-agents", w: 1280, h: 800, prep: talk("w1")},
		{name: "tablet-agents-working", w: 1280, h: 800, prep: func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "api", "w4") }},
		{name: "tablet-agents-refused", w: 1280, h: 800, prep: func(a *phone.App, f *fixture) {
			f.refuse = noGrant()
			a.SetTab(phone.TabAgents)
		}},
		{name: "fold-agents", w: 841, h: 701, prep: talk("w1")},
		{name: "tablet", w: 1280, h: 800, prep: func(a *phone.App, f *fixture) {
			a.Open(phone.Route{Kind: 1, Machine: "devbox", Session: "web", Title: "web"}, false)
		}},
	}
	shots = append(shots, safeShots(click)...)
	shots = append(shots, reviewShots(click)...)
	shots = append(shots, pairShots(click)...)
	shots = append(shots, alertShots()...)
	shots = append(shots, mediaShots(click)...)
	shots = append(shots, previewShots(click)...)
	shots = append(shots, lookShots(click)...)
	shots = append(shots, itemShots()...)
	for _, sh := range shots {
		for _, dark := range []bool{true, false} {
			name := sh.name + map[bool]string{true: "-dark", false: "-light"}[dark]
			if *only != "" && !strings.Contains(name, *only) {
				continue
			}
			f := fixtures()
			f.fold, f.light = sh.fold, !dark
			app := phone.New(f, phone.Hooks{Dictate: f.web.dictate, AskAccess: f.web.access, AskWeb: f.web.ask, OpenPage: f.web.open, Keep: sh.keep, Version: "0.1.0", Scan: f.camera, Camera: func() phone.CameraState { return f.lens }, CameraSettings: func() {}, Kept: func(name string) []byte { return []byte(sh.kept[name]) }}, phone.Settings{Notifications: true})
			app.SystemDark = dark
			cut = func() { f.machines[0].Status.State = dc.TransportDown }
			app.Now = func() time.Time { return now.Add(f.later) }
			if sh.prep != nil {
				sh.prep(app, f)
			}
			tt := ui.NewTesterWith(app.View, sh.w, sh.h, ui.TesterOptions{Dark: dark, Now: now})
			tt.SetScale(2)
			tt.SetInsets(24, 0, 16, 0)
			if sh.zoom > 0 {
				tt.SetZoom(sh.zoom)
			}
			for range 6 {
				tt.Frame()
				time.Sleep(5 * time.Millisecond)
			}
			if sh.act != nil {
				sh.act(tt)
				tt.Advance(3 * time.Second)
				for range 4 {
					tt.Frame()
				}
			}
			img := tt.Image()
			if f.waitFor != nil {
				close(f.waitFor)
			}
			path := filepath.Join(*out, name+".png")
			fh, err := os.Create(path)
			if err != nil {
				log.Fatal(err)
			}
			if err := png.Encode(fh, img); err != nil {
				log.Fatal(err)
			}
			_ = fh.Close()
			fmt.Println(path)
		}
	}
}
