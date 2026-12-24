package session

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func allWindows(d *Daemon) map[string]WindowState {
	out := make(map[string]WindowState)
	for _, s := range d.manager.AllSessions() {
		for _, w := range s.GetState().Windows {
			out[w.ID] = w
		}
	}
	return out
}

func openVerbs(repo, pane, tag string) map[string]map[string]any {
	in := func(more map[string]any) map[string]any {
		more["session"] = "a"
		return more
	}
	sleep := []string{"sleep", "600"}
	return map[string]map[string]any{
		"new-window":   in(map[string]any{"command": sleep}),
		"split-window": in(map[string]any{"command": sleep, "window": pane, "side": "right"}),
		"popup":        in(map[string]any{"command": sleep, "scratch": true, "scratch_name": tag}),
		"start-agent":  in(map[string]any{"agent": "sleep 600", "no_wait": true}),
		"tml-open":     in(map[string]any{"doc": "<col><text>x</text></col>", "target": "pane"}),
		"rail-pane":    in(map[string]any{"command": sleep, "key": tag, "width": 20, "height": 10}),
		"run-command":  in(map[string]any{"command": "NewWindow", "args": append([]string{"n"}, sleep...)}),
		"new-session":  {"name": tag, "command": sleep},
		"new-worktree": {"repo": repo, "branch": tag + "-tree", "command": sleep},
		"fan":          {"repo": repo, "name": tag + "-fan", "count": 1, "agent": "sleep 600", "prompt": "x"},
	}
}

// TestEveryNewPaneSaysWhoOpenedIt: each verb that opens a pane writes the pane
// that asked for it, and one more than its depth. A caller that is no pane
// leaves no record.
func TestEveryNewPaneSaysWhoOpenedIt(t *testing.T) {
	repo := testutil.GitRepo(t)
	d, _, a1, _, _ := scopeFixture(t)
	_ = d.manager.GetSession("a").mutateState(func(st *SessionState) error { st.AutoTiling = true; return nil })
	pane := ""
	d.setApprovalPeer(func(*connState) (bool, string) { return pane != "", pane })
	token := func(cs *connState) {
		cs.tokenBound.Store(&tokenAuthority{label: "phone", grants: GrantAdmin})
	}
	for _, c := range []struct {
		name, pane string
		set        func(*connState)
	}{
		{name: "person"},
		{name: "pane", pane: a1},
		{name: "token", set: token},
		{name: "link", set: func(cs *connState) { cs.viaLink = true }},
		{name: "inside", set: func(cs *connState) { cs.peerPID = 0 }},
	} {
		for verb, params := range openVerbs(repo, a1, c.name) {
			pane = c.pane
			cs := &connState{clientID: c.name, done: make(chan struct{}), peerPID: os.Getpid()}
			if c.set != nil {
				c.set(cs)
			}
			before := allWindows(d)
			_, verr := verbRegistry()[verb].handler(d, cs, []byte(jsonParams(params)))
			made := 0
			for id, w := range allWindows(d) {
				if _, old := before[id]; old {
					continue
				}
				made++
				byPane := w.StartedBy != nil && w.StartedBy.Window == a1 && w.ChainDepth == 1
				if byPane != (c.pane != "") || c.pane == "" && w.StartedBy != nil {
					t.Errorf("%s from the %s: started by %+v at depth %d", verb, c.name, w.StartedBy, w.ChainDepth)
				}
			}
			if made == 0 {
				t.Errorf("%s from the %s opened no pane: %v", verb, c.name, verr)
			}
			if verb == "rail-pane" {
				_, _ = d.verbRailPane(cs, []byte(`{"session":"a","off":true}`))
			}
		}
	}
}

// TestEveryPaneStartsInOnePlace: a pane made past startWindow has no record
// of who opened it.
func TestEveryPaneStartsInOnePlace(t *testing.T) {
	calls := regexp.MustCompile(`\.(AddDaemonWindow(With)?|CreatePTY)\(`)
	allowed := []string{"pane_opener.go", "session_ops.go", "daemon_handlers.go"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(calls.FindAll(data, -1)); n > 0 && !slices.Contains(allowed, f) && !regexp.MustCompile("_test\\.go$").MatchString(f) {
			t.Errorf("%s makes a pane %d times. Use startWindow", f, n)
		}
	}
}
