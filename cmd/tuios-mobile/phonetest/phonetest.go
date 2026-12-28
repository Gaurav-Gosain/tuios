// Package phonetest is a phone.Backend with fixed data, for the tests and the
// frames of the phone app's screens.
package phonetest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Now is the time of the fixed data.
var Now = time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC)

// Ago is d before Now, as the daemon writes times.
func Ago(d time.Duration) int64 { return Now.Add(-d).UnixNano() }

// Backend is the fixed data. Set its fields before the app reads them. Calls
// holds what the app asked, as "verb machine words".
type Backend struct {
	Machines []phone.Machine
	Fold     phone.Fold
	Keyboard bool
	// Fail is what each call to a machine returns.
	Fail error
	// Talks are what Transcript returns for a window, Unread its error, Waiting
	// what the queue holds, Asks what the screen of an agent asks, Tree what
	// Layout returns, and Screen what a pane shows.
	Talks   map[string]appui.Page
	Tree    *phone.Tree
	Screen  string
	Unread  error
	Waiting []phone.Queued
	Asks    dc.Prompt
	// Hold keeps Transcript waiting until it closes.
	Hold chan struct{}
	// Messages are the messages between agents.
	Messages []dc.Message
	// Picture is each picture of a conversation.
	Picture []byte
	// Panes is what Windows returns, and nil is a pane with an agent and a
	// shell.
	Panes []dc.WindowRow
	// On answers a verb of Call and Do by its name. Its result fills what the
	// app reads. A verb that is not in it changes nothing.
	On map[string]func(machine string, params map[string]any) (any, error)
	// OldDaemon says that the daemons compare no if_ parameters.
	OldDaemon bool
	// Tasks are the task cards of each machine. See AnswerTasks.
	Tasks map[string][]dc.Task
	// OnQueue takes the messages, and nil takes each one.
	OnQueue func(machine string, q dc.QueuedPrompt) (string, error)
	// OnPair and OnAdd stand in for Pair and Add.
	OnPair func(ctx context.Context, link, name string, step func(phone.PairStep)) (phone.Paired, error)
	OnAdd  func(addr, user string) (string, error)
	// PaneErr is why no pane has a link, and PaneWaiting and PaneLate what the
	// person typed meanwhile.
	PaneErr               string
	PaneWaiting, PaneLate int
	// PaneLateIn is the one pane of PaneLate. Without it each pane has it.
	PaneLateIn string

	// OnRead stands in for the way to the machine: Windows and Layout call it
	// first, and wait for it.
	OnRead func(verb string)

	mu          sync.Mutex
	calls, acts []string
	snaps       int
	// Prompts are the questions that the panes show, by window, and Approvals
	// the requests that wait, by their id.
	Prompts   map[string]dc.Prompt
	Approvals map[string]dc.Approval
	panes     map[string]*Pane
}

// New is three machines with agents in each state.
func New() *Backend {
	agents := []dc.Agent{
		{Window: "w1", Session: "web", Name: "auth-refresh", Harness: "claude-code", State: dc.AgentNeedsInput, StateAt: Ago(40 * time.Second), Cwd: "/home/me/src/web"},
		{Window: "w3", Session: "api", Name: "flaky-tests", Harness: "codex", State: dc.AgentNeedsInput, StateAt: Ago(2 * time.Minute)},
		{Window: "w4", Session: "api", Name: "billing-split", Harness: "claude-code", State: dc.AgentWorking, StateAt: Ago(4*time.Minute + 12*time.Second), Message: "Editing internal/billing/split.go"},
		{Window: "w5", Session: "web", Name: "dark-mode", Harness: "codex", State: "done", FinishedUnread: true, StateAt: Ago(18 * time.Minute), Meta: map[string]any{"prompt": "Add a dark mode switch to the settings page and keep the choice after a reload."}},
		{Window: "w6", Session: "api", Name: "rate-limits", Harness: "claude-code", State: dc.AgentIdle, StateAt: Ago(3 * time.Hour), Meta: map[string]any{"prompt": "Explain how the rate limiter counts retries."}},
	}
	items := []dc.AttentionItem{
		{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Harness: "claude-code", Name: "auth-refresh",
			Summary: "approve Bash: go test ./internal/auth/... -run Refresh -count=1", RequestID: "r1", Options: []string{"once", "always", "deny"},
			AlwaysScope: []string{"Bash(go test:*)"}, Since: Ago(40 * time.Second)},
		{ID: "a2", Kind: dc.AttentionQuestion, Session: "api", Window: "w3", Harness: "codex", Name: "flaky-tests",
			Summary: "Quarantine TestUploadRetry, or fix the race in the upload queue?", Since: Ago(2 * time.Minute)},
	}
	devbox := phone.Machine{Name: "devbox", Addrs: []string{"devbox:22"}, Addr: "devbox:7420", Via: "tuios://", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected, tuios v0.14.0, 12 ms", RTTMillis: 12}}
	devbox.State = appui.State{Agents: agents, Items: items, Sessions: []dc.SessionRow{{Name: "web", ID: "id-web", Dir: "web", Cwd: "/home/me/src/web"}, {Name: "api", ID: "id-api", Dir: "api", Cwd: "/home/me/src/api"}}, Up: true}
	devbox.State.Inbox = appui.BuildInbox(devbox.State.Agents, devbox.State.Items)

	laptop := phone.Machine{Name: "laptop", Addrs: []string{"192.168.1.20:22", "laptop.example.ts.net:22"}, Addr: "192.168.1.20:22", Via: "SSH", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected over SSH, 31 ms", RTTMillis: 31}}
	lagents := []dc.Agent{{Window: "w9", Session: "tuios", Name: "docs-sync", Harness: "gemini", State: dc.AgentWorking, StateAt: Ago(65 * time.Second), Message: "Reading cmd/tuios/flags.go"}}
	laptop.State = appui.State{Agents: lagents, Sessions: []dc.SessionRow{{Name: "tuios", ID: "id-tuios", Dir: "tuios", Cwd: "/home/me/dev/tuios"}}, Up: true}
	laptop.State.Inbox = appui.BuildInbox(lagents, nil)

	build := phone.Machine{Name: "build-01", Addrs: []string{"build-01:22"}, Addr: "build-01:22", Via: "SSH", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected over SSH, 48 ms", RTTMillis: 48}}
	bagents := []dc.Agent{{Window: "w7", Session: "infra", Name: "migrations", Harness: "claude-code", State: dc.AgentErrored, StateAt: Ago(6 * time.Minute), Reason: "relation users_v2 already exists"}}
	build.State = appui.State{Agents: bagents, Sessions: []dc.SessionRow{{Name: "infra", ID: "id-infra", Dir: "infra", Cwd: "/srv/infra"}}, Up: true}
	build.State.Inbox = appui.BuildInbox(bagents, nil)
	return &Backend{Talks: Talks(), Machines: []phone.Machine{devbox, laptop, build}}
}

// Down is m without a connection.
func Down(m phone.Machine) phone.Machine {
	m.Status = dc.TransportStatus{State: dc.TransportDown, Text: "No answer"}
	m.Advice = "Start " + m.Name + ", then try again."
	m.Via, m.Addr, m.NoRoute = "", "", true
	return m
}

// AddMachines adds n machines without agents: host-1, host-2 and so on.
func (b *Backend) AddMachines(n int, up bool) {
	for i := range n {
		m := phone.Machine{Name: fmt.Sprintf("host-%d", i+1), Via: "SSH", Status: dc.TransportStatus{State: dc.TransportUp, Text: "Connected over SSH, 20 ms", RTTMillis: 20}}
		m.State = appui.State{Up: true}
		if !up {
			m = Down(m)
			m.State = appui.State{}
		}
		b.Machines = append(b.Machines, m)
	}
}

// Calls are what the app asked so far.
func (b *Backend) Calls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

// Acts are the calls so far that name what they act on in full: the machine, the
// pane, the request and what else the app sent.
func (b *Backend) Acts() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.acts...)
}

func (b *Backend) act(words ...any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.acts = append(b.acts, fmt.Sprintln(words...))
}

func (b *Backend) note(words ...string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, strings.Join(words, " "))
	return b.Fail
}

// Snapshots is how often the app asked for all it shows.
func (b *Backend) Snapshots() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.snaps
}

// Change changes the data while the app runs.
func (b *Backend) Change(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn()
}

// Snapshot implements phone.Backend, as the other methods do.
func (b *Backend) Snapshot() phone.Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.snaps++
	return phone.Snapshot{Machines: append([]phone.Machine(nil), b.Machines...), Fold: b.Fold, Keyboard: b.Keyboard}
}

func (b *Backend) Decide(m string, it dc.AttentionItem, reply dc.ApprovalReply) error {
	b.act("decide", m, it.ID, it.RequestID, reply.Decision, reply.Message)
	return b.note("decide", m, it.ID, reply.Decision)
}

func (b *Backend) AnswerAsk(m string, it dc.AttentionItem, answer string) error {
	b.act("answer-ask", m, it.ID, it.RequestID, answer)
	return b.note("answer-ask", m, it.ID, answer)
}

func (b *Backend) Approval(m, id string) (dc.Approval, error) {
	ap := b.Approvals[id]
	ap.RequestID = id
	return ap, b.note("approval", m, id)
}

func (b *Backend) Prompt(m, session, window string) (dc.Prompt, error) {
	if p, ok := b.Prompts[window]; ok {
		return p, b.note("prompt", m, session, window)
	}
	return b.Asks, b.note("prompt", m, session, window)
}

func (b *Backend) Answer(m, session, window string, p dc.PromptAnswer) (dc.PromptResult, error) {
	b.act("answer", m, session, window, p.PromptID, p.Action, p.Value)
	return dc.PromptResult{}, b.note("answer", m, session, window)
}

func (b *Backend) Mail(m, session, window, text string) error {
	b.act("mail", m, session, window, text)
	return b.note("mail", m, session, window, text)
}

func (b *Backend) Transcript(m, session, window, after, before string) (appui.Page, error) {
	if err := b.note("transcript", m, session, window); err != nil {
		return appui.Page{}, err
	}
	if b.Hold != nil {
		<-b.Hold
	}
	if b.Unread != nil {
		return appui.Page{}, b.Unread
	}
	if after != "" || before != "" {
		return appui.Page{Cursor: after}, nil
	}
	return b.Talks[window], nil
}

func (b *Backend) Thread(m, session string) ([]dc.Message, error) {
	return b.Messages, b.note("thread", m, session)
}

func (b *Backend) Call(m, verb string, params map[string]any, out any) error {
	b.act(verb, m, params)
	if err := b.note(verb, m); err != nil {
		return err
	}
	var got any
	switch on := b.On[verb]; {
	case on != nil:
		var err error
		if got, err = on(m, params); err != nil {
			return err
		}
	case verb == "list-sessions":
		got = b.sessions(m)
	default:
		return nil
	}
	if out == nil {
		return nil
	}
	data, err := json.Marshal(got)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

var folders = map[string]string{"web": "/home/me/src/web", "api": "/home/me/src/api", "tuios": "/home/me/dev/tuios", "infra": "/srv/infra"}

func (b *Backend) sessions(m string) any {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range b.Machines {
		if x.Name == m {
			return map[string]any{"sessions": x.State.Sessions}
		}
	}
	return nil
}

func (b *Backend) CallAs(t phone.Target, verb string, params map[string]any, out any) error {
	b.mu.Lock()
	for _, m := range b.Machines {
		if m.Name == t.Machine && t.Daemon != "" && m.State.Daemon != t.Daemon {
			b.mu.Unlock()
			return dc.ErrOtherDaemon
		}
	}
	b.mu.Unlock()
	return b.Call(t.Machine, verb, params, out)
}

func (b *Backend) Conditions(phone.Target) (bool, error) { return !b.OldDaemon, nil }

func (b *Backend) Windows(m, session string) ([]dc.WindowRow, error) {
	if b.OnRead != nil {
		b.OnRead("windows")
	}
	b.mu.Lock()
	panes := b.Panes
	b.mu.Unlock()
	if panes != nil {
		return panes, b.note("windows", m, session)
	}
	return []dc.WindowRow{{ID: "w1", DisplayName: "auth-refresh", Cwd: folders[session]}, {ID: "w2", DisplayName: "shell", Cwd: folders[session]}}, b.note("windows", m, session)
}

func (b *Backend) Layout(m, session string) (*phone.Tree, error) {
	if b.OnRead != nil {
		b.OnRead("layout")
	}
	if b.Tree != nil {
		return b.Tree, b.note("layout", m, session)
	}
	return &phone.Tree{Row: true, Ratio: 0.58, A: &phone.Tree{Pane: "w1"}, B: &phone.Tree{Pane: "w2"}}, b.note("layout", m, session)
}

func (b *Backend) SetLayout(m, session string, _ *phone.Tree) error {
	return b.note("set-layout", m, session)
}

func (b *Backend) OpenPane(m, session, window string, changed func()) phone.Pane {
	_ = b.note("open-pane", m, session, window)
	screen := b.Screen
	if screen == "" {
		screen = Shell
	}
	p := &Pane{b: b, machine: m, window: window, t: termview.New(80, 24, termview.Palette{}, nil), screen: screen, changed: changed}
	_, _ = p.t.Write([]byte(screen))
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.panes == nil {
		b.panes = map[string]*Pane{}
	}
	b.panes[window] = p
	return p
}

// Pane is the pane of a window that the app opened last, or nil.
func (b *Backend) Pane(window string) *Pane {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.panes[window]
}

func (b *Backend) Pair(ctx context.Context, link, name string, step func(phone.PairStep)) (phone.Paired, error) {
	if b.OnPair != nil {
		_ = b.note("pair", link, name)
		return b.OnPair(ctx, link, name, step)
	}
	return phone.Paired{Name: "devbox"}, b.note("pair", link, name)
}

func (b *Backend) DeviceName() string    { return "My-Phone" }
func (b *Backend) Retry(m string)        { _ = b.note("retry", m) }
func (b *Backend) Forget(m string) error { return b.note("forget", m) }
func (b *Backend) Refresh()              { _ = b.note("refresh") }
func (b *Backend) PublicKey() string     { return "ssh-ed25519 AAAAexample-key-for-frames tuios-mobile" }

func (b *Backend) Add(_ context.Context, addr, user string) (string, error) {
	if b.OnAdd != nil {
		_ = b.note("add", addr, user)
		return b.OnAdd(addr, user)
	}
	return addr, b.note("add", addr, user)
}

func (b *Backend) Mark(m string, params map[string]any) (string, error) {
	action, _ := params["action"].(string)
	id, _ := params["id"].(string)
	b.act("mark", m, params)
	return id, b.note("mark", m, action, id)
}

func (b *Backend) Dismiss(m, id string) error {
	b.act("dismiss", m, id)
	return b.note("dismiss", m, id)
}

func (b *Backend) AskRights(m string) phone.Rights {
	for _, x := range b.Machines {
		if x.Name == m {
			return x.Rights
		}
	}
	return phone.Rights{}
}

func (b *Backend) Do(m, verb string, params map[string]any) (map[string]any, error) {
	var out map[string]any
	return out, b.Call(m, verb, params, &out)
}

func (b *Backend) Queue(m string, q dc.QueuedPrompt) (string, error) {
	b.act("queue", m, q.Session, q.Window, q.Text)
	if err := b.note("queue", m, q.Session, q.Window, q.Text); err != nil {
		return "", err
	}
	if b.OnQueue != nil {
		return b.OnQueue(m, q)
	}
	return "q1", nil
}

func (b *Backend) Queued(t phone.Target) ([]phone.Queued, error) {
	return b.Waiting, b.note("queued", t.Machine, t.Session, t.Window)
}

func (b *Backend) Unqueue(t phone.Target, id string, _ dc.Expect) error {
	b.act("unqueue", t.Machine, t.Session, t.Window, id)
	return b.note("unqueue", t.Machine, t.Session, t.Window, id)
}

func (b *Backend) SendNow(t phone.Target, text string, _ dc.Expect) error {
	b.act("send-now", t.Machine, t.Session, t.Window, text)
	return b.note("send-now", t.Machine, t.Session, t.Window, text)
}

// ErrOffline is a Fail for a machine that is away.
var ErrOffline = errors.New("The machine does not answer.")

// Shell is a screen of a shell in a project.
const Shell = "\x1b[1;34m~/src/web\x1b[0m \x1b[35mmain\x1b[0m\r\n" +
	"\x1b[32m$\x1b[0m git status --short\r\n" +
	" \x1b[31mM\x1b[0m internal/auth/refresh.go\r\n" +
	" \x1b[31mM\x1b[0m internal/auth/refresh_test.go\r\n" +
	"\x1b[31m??\x1b[0m internal/auth/testdata/expired.json\r\n" +
	"\r\n" +
	"\x1b[1;34m~/src/web\x1b[0m \x1b[35mmain\x1b[0m\r\n" +
	"\x1b[32m$\x1b[0m go test ./internal/auth/...\r\n" +
	"\x1b[32mok\x1b[0m    web/internal/auth          1.204s\r\n" +
	"\x1b[31mFAIL\x1b[0m  web/internal/auth/session  0.318s\r\n" +
	"\r\n" +
	"\x1b[1mTestRefreshKeepsScopes\x1b[0m\r\n" +
	"    refresh_test.go:118: scopes = [read], want [read write]\r\n" +
	"\r\n" +
	"See \x1b]8;;https://example.com/runs/4182\x1b\\example.com/runs/4182\x1b]8;;\x1b\\ for the full log.\r\n" +
	"\r\n" +
	"\x1b[1;34m~/src/web\x1b[0m \x1b[35mmain\x1b[0m\r\n" +
	"\x1b[32m$\x1b[0m "

// Pane is a pane with a fixed screen.
type Pane struct {
	b       *Backend
	machine string
	window  string
	t       *termview.Term
	screen  string
	changed func()

	mu  sync.Mutex
	got string
}

// Got is what the person typed.
func (p *Pane) Got() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.got
}

func (p *Pane) Send(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.b.act("type", p.machine, p.window, strconv.Quote(string(b)))
	p.got += string(b)
}

// LosePanes ends the link of every open pane for the reason why. Without a
// reason it brings the links back.
func (b *Backend) LosePanes(why string) {
	b.mu.Lock()
	b.PaneErr = why
	panes := slices.Collect(maps.Values(b.panes))
	b.mu.Unlock()
	for _, p := range panes {
		p.changed()
	}
}

func (p *Pane) Term() *termview.Term { return p.t }
func (p *Pane) Used()                {}
func (p *Pane) Err() string          { return p.b.PaneErr }
func (p *Pane) Refusal() error       { return nil }
func (p *Pane) Unsent() (int, int) {
	if in := p.b.PaneLateIn; in != "" && in != p.window {
		return p.b.PaneWaiting, 0
	}
	return p.b.PaneWaiting, p.b.PaneLate
}
func (p *Pane) SendUnsent()  { p.b.PaneLate = 0 }
func (p *Pane) DropUnsent()  { p.b.PaneLate = 0 }
func (p *Pane) Closed() bool { return false }
func (p *Pane) Close()       {}

func (p *Pane) Fit(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	if f := p.t.Frame(); f.Cols == cols && f.Rows == rows {
		return
	}
	p.t.Resize(cols, rows)
	_, _ = p.t.Write([]byte("\x1b[H\x1b[2J" + p.screen))
	p.changed()
}

func (b *Backend) TranscriptImage(m, session, window, id string) ([]byte, error) {
	return b.Picture, b.note("transcript-image", m, session, window, id)
}
