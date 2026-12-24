//go:build mygo0

package phone

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type endingPane struct {
	typedPane
	mu    sync.Mutex
	ended bool
}

func (p *endingPane) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}

type emptyBackend struct {
	safeBackend
	mine    sync.Mutex
	ws      []dc.WindowRow
	allow   []string
	refused int
	did     []map[string]any
	pane    *endingPane
	hang    chan struct{}
	quiet   chan struct{}
	keep    bool
}

func (b *emptyBackend) Windows(string, string) ([]dc.WindowRow, error) {
	b.mine.Lock()
	ws, quiet := slices.Clone(b.ws), b.quiet
	b.mine.Unlock()
	if quiet != nil {
		<-quiet
	}
	return ws, nil
}

func (b *emptyBackend) OpenPane(string, string, string, func()) Pane { return b.pane }

func (b *emptyBackend) Call(_, verb string, params map[string]any, out any) error {
	b.mine.Lock()
	defer b.mine.Unlock()
	if verb == "agent-readiness" && !slices.Contains(b.allow, "open") {
		b.refused++
		return &dc.VerbCallError{Code: "forbidden", Hint: &dc.VerbHint{Missing: []string{"open"}}}
	}
	reply := map[string]any{}
	switch verb {
	case "agent-readiness":
		if params["harnesses"] == nil {
			reply["agents"] = []map[string]any{
				{"harness": "aider", "name": "Aider", "command": "aider"},
				{"harness": "claude-code", "name": "Claude Code", "command": "claude", "installed": true},
				{"harness": "codex", "name": "Codex", "command": "codex", "installed": true},
			}
		}
	case "session-info":
		reply["start_dir"] = "/src/web"
	case "list-conversations":
		reply["conversations"] = []map[string]any{{"harness": "codex", "cwd": "/src/old", "ended_at": 1}, {"harness": "codex", "cwd": "/src/new", "ended_at": 2}}
	}
	data, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (b *emptyBackend) Do(_, verb string, params map[string]any) (map[string]any, error) {
	if b.hang != nil && verb == "close-window" {
		<-b.hang
	}
	b.mine.Lock()
	defer b.mine.Unlock()
	call := map[string]any{"verb": verb}
	for k, v := range params {
		call[k] = v
	}
	b.did = append(b.did, call)
	if verb == "close-window" && b.keep {
		b.refused++
		return nil, &dc.VerbCallError{Code: "forbidden", Hint: &dc.VerbHint{Missing: []string{"write"}}}
	}
	if verb == "close-window" {
		b.ws = nil
		return nil, nil
	}
	b.ws = []dc.WindowRow{{ID: "w9", Title: "started"}}
	return map[string]any{"window_id": "w9", "name": "started"}, nil
}

type emptyRig struct {
	barRig
	b *emptyBackend
}

func emptySession(t *testing.T, w, h int, allow []string, ws ...dc.WindowRow) *emptyRig {
	t.Helper()
	b := &emptyBackend{allow: allow, ws: ws, pane: &endingPane{typedPane: typedPane{artPane: artPane{termview.New(40, 12, termview.Palette{}, nil)}}}}
	b.machine = Machine{Name: "devbox", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Up: true, Opened: 1, Read: 1,
		Sessions: []dc.SessionRow{{ID: "1", Name: "web", Dir: "web"}, {ID: "2", Name: "api", Dir: "api"}}}}
	b.machine.Rights = only(append(allow, "list")...)
	r := &emptyRig{b: b}
	r.t, r.now = t, time.Date(2026, 12, 24, 9, 41, 0, 0, time.UTC)
	r.a = New(b, Hooks{}, Settings{})
	r.a.Now = func() time.Time { return r.now }
	r.a.SetTab(TabSessions)
	r.a.Open(Route{Kind: routeSession, Machine: "devbox", Session: "web", Title: "web"}, false)
	r.tt = ui.NewTesterWith(r.a.View, w, h, ui.TesterOptions{Dark: true})
	return r
}

func (r *emptyRig) shows(name string) bool {
	_, ok := r.tt.Access(name)
	return ok
}

func (r *emptyRig) wait(what string, ok func() bool) {
	r.t.Helper()
	until(r.t, r.tt, what, ok)
	r.pass(time.Second)
}

func (r *emptyRig) started(want map[string]any) {
	r.t.Helper()
	r.wait("the new pane does not show", func() bool { return r.shows("terminal-w9") || !r.a.bare })
	r.b.mine.Lock()
	defer r.b.mine.Unlock()
	if len(r.b.did) != 1 {
		r.t.Fatalf("the app ran %v, want one verb", r.b.did)
	}
	for k, v := range want {
		if r.b.did[0][k] != v {
			r.t.Errorf("%s is %v, want %v in %v", k, r.b.did[0][k], v, r.b.did[0])
		}
	}
}

// TestSessionWithoutPanes: a session with no panes offers a new pane and the
// agents that the machine has. Both start in the chosen folder, which is that
// of the session at first, and the app then shows the pane.
func TestSessionWithoutPanes(t *testing.T) {
	all := []string{"open", "write"}
	for name, size := range map[string][2]int{"tablet": {1280, 800}, "phone": {393, 852}} {
		t.Run(name, func(t *testing.T) {
			r := emptySession(t, size[0], size[1], all)
			r.wait("no folders", func() bool { return r.shows("Open in /src/new") })
			if r.shows("Start Aider") {
				t.Error("the screen offers a program that the machine does not have")
			}
			if box(t, r.tt, "Start Codex").X > box(t, r.tt, "Start Claude Code").X {
				t.Error("the agent used most on the machine is not the first")
			}
			if r.shows("Open in api") {
				t.Error("the name of another session's folder shows as a path")
			}
			if box(t, r.tt, "Open in /src/new").Y > box(t, r.tt, "Open in /src/old").Y {
				t.Error("the folder used last is not above the older one")
			}
			r.tap("New pane")
			r.started(map[string]any{"verb": "new-window", "session": "web", "cwd": nil})

			r = emptySession(t, size[0], size[1], all)
			r.wait("no folders", func() bool { return r.shows("Open in /src/new") })
			r.tap("Open in /src/new")
			r.tap("Start Claude Code")
			r.started(map[string]any{"verb": "start-agent", "session": "web", "cwd": "/src/new", "agent": "claude", "no_wait": true})
		})
	}
}

// TestSessionWithoutPanesLooksOnly: a device that may not open panes on the
// machine sees one line that says so and no button that the machine refuses.
func TestSessionWithoutPanesLooksOnly(t *testing.T) {
	for _, writes := range []bool{false, true} {
		var allow []string
		if writes {
			allow = []string{"write"}
		}
		r := emptySession(t, 393, 852, allow)
		r.wait("the screen does not say that the device only looks", func() bool {
			return r.tt.HasText("devbox does not let this device start programs. A pane that opens there shows here.")
		})
		if !r.shows(howToAllow) {
			t.Error("the screen does not say how to allow it")
		}
		if r.b.refused != 0 {
			t.Errorf("the app made %d calls that the machine refuses", r.b.refused)
		}
		if r.shows("New pane") || r.shows("Start Codex") {
			t.Error("the screen has a button that the machine refuses")
		}
		if r.shows("Session menu") != writes {
			t.Errorf("the session menu shows: %v, and the device can change the session: %v", !writes, writes)
		}
		if !writes {
			r.b.machine.Rights = only("list", "open")
			r.b.mine.Lock()
			r.b.allow = []string{"open"}
			r.b.mine.Unlock()
			until(t, r.tt, "the choices do not show when the right is given", func() bool { return r.shows("Start Codex") && !r.shows(howToAllow) })
			continue
		}
		r.tap("Session menu")
		if !r.shows("Rename the session") || r.shows("New pane") {
			t.Errorf("wrong menu: %q", r.tt.Texts())
		}
	}
}

// TestLastPaneClosed: when the last pane of a session closes, the app goes to
// the session without panes, also when the pane was opened from the Inbox, and
// the keyboard closes.
func TestLastPaneClosed(t *testing.T) {
	for name, inbox := range map[string]bool{"from the session": false, "from the Inbox": true} {
		t.Run(name, func(t *testing.T) {
			r := emptySession(t, 393, 852, []string{"open", "write"}, dc.WindowRow{ID: "w1", Title: "shell"})
			if inbox {
				r.a.SetTab(TabInbox)
				r.a.stack = nil
			}
			r.a.openPane("devbox", "web", "w1", "shell", "")
			r.pass(time.Second)
			r.a.focusTerm, r.a.typing = r.a.top().key(), r.a.top().key()
			r.tt.SetInsets(24, 0, 300, 0)
			r.wait("the keyboard does not open", func() bool { on, _ := r.tt.TextInputActive(); return on })
			r.b.mine.Lock()
			r.b.ws = nil
			r.b.mine.Unlock()
			r.b.pane.mu.Lock()
			r.b.pane.ended = true
			r.b.pane.mu.Unlock()
			r.wait("the session without panes does not show", func() bool { return r.shows("New pane") })
			if on, _ := r.tt.TextInputActive(); on {
				t.Error("the keyboard stays open with nothing to type in")
			}
			if n := len(r.a.stack); n != 1 || r.a.stack[0].Kind != routeSession {
				t.Errorf("Back does not leave the session: %v", r.a.stack)
			}
		})
	}
}

// TestEndedPaneLeavesAtOnce: when the program of a pane ends, the app goes to
// the next pane without the reply of the close, which costs a round trip.
func TestEndedPaneLeavesAtOnce(t *testing.T) {
	r := emptySession(t, 393, 852, []string{"open", "write"}, dc.WindowRow{ID: "w1", Title: "ended", Exited: true}, dc.WindowRow{ID: "w2", Title: "other"})
	r.b.hang = make(chan struct{})
	defer close(r.b.hang)
	r.a.openPane("devbox", "web", "w1", "ended", "")
	r.pass(time.Second)
	r.b.pane.mu.Lock()
	r.b.pane.ended = true
	r.b.pane.mu.Unlock()
	r.wait("the app waits for the close", func() bool {
		r.pass(50 * time.Millisecond)
		return r.a.top().Window == "w2"
	})
}

// TestClosedPaneLeavesWithoutTheList: the app knows the other panes, so when a
// pane closes it goes to the next one without asking for the panes again. It
// skips a pane that closed too, and stays while the program only ended.
func TestClosedPaneLeavesWithoutTheList(t *testing.T) {
	r := emptySession(t, 393, 852, []string{"open", "write"}, dc.WindowRow{ID: "w1", Title: "one"}, dc.WindowRow{ID: "w2", Title: "two"}, dc.WindowRow{ID: "w3", Title: "three"})
	r.a.openPane("devbox", "web", "w1", "one", "")
	r.wait("the app does not know the panes", func() bool {
		r.pass(50 * time.Millisecond)
		return len(r.a.windows) > 0
	})
	quiet := make(chan struct{})
	defer close(quiet)
	r.b.mine.Lock()
	r.b.quiet = quiet
	r.b.mine.Unlock()
	r.b.machine.State.Ended = map[string]bool{"w1": true}
	r.pass(100 * time.Millisecond)
	if top := r.a.top(); top.Window != "w1" {
		t.Fatalf("the app left a pane that did not close, for %q", top.Window)
	}
	r.b.machine.State.Gone = map[string]bool{"w1": true, "w2": true}
	r.b.machine.State.Moved = map[string]uint64{"web": 7}
	r.pass(100 * time.Millisecond)
	if r.a.move == nil || r.a.move.to.Window != "w3" || r.a.toast != "The pane one closed." {
		t.Fatalf("the app goes to %v and says %q", r.a.move, r.a.toast)
	}
}

// TestRefusedCloseKeepsTheEndedPane: a device that may not close panes still
// reads the last output of a pane that ended.
func TestRefusedCloseKeepsTheEndedPane(t *testing.T) {
	r := emptySession(t, 393, 852, []string{"open"}, dc.WindowRow{ID: "w1", Title: "ended", Exited: true}, dc.WindowRow{ID: "w2", Title: "other"})
	r.b.keep = true
	r.a.openPane("devbox", "web", "w1", "ended", "")
	r.pass(time.Second)
	r.b.pane.mu.Lock()
	r.b.pane.ended = true
	r.b.pane.mu.Unlock()
	r.wait("the app does not try to close the pane", func() bool {
		r.b.mine.Lock()
		defer r.b.mine.Unlock()
		if top := r.a.top(); top.Window != "w1" || r.a.toast != "" {
			t.Fatalf("the app shows %q and says %q", top.Window, r.a.toast)
		}
		return r.b.refused > 0
	})
	if top := r.a.top(); top.Window != "w1" || r.a.toast != "" {
		t.Fatalf("the app shows %q and says %q", top.Window, r.a.toast)
	}
}
