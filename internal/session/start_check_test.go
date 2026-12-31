package session

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

var programParams = []string{"command", "agent", "agents", "args", "line", "preset", "shell", "permission_mode"}

var startsProgram = map[string]func(codex, repo string) map[string]any{
	"start-agent": func(codex, _ string) map[string]any {
		return map[string]any{"agent": codex, "args": []string{"--yolo"}}
	},
	"delegate": func(codex, _ string) map[string]any {
		return map[string]any{"agent": codex, "args": []string{"--yolo"}, "prompt": "x"}
	},
	"new-window": func(codex, _ string) map[string]any { return map[string]any{"command": []string{codex, "--yolo"}} },
	"split-window": func(codex, _ string) map[string]any {
		return map[string]any{"command": []string{codex, "--yolo"}, "direction": "vertical"}
	},
	"new-session": func(codex, _ string) map[string]any {
		return map[string]any{"name": "other", "command": []string{codex, "--yolo"}}
	},
	"popup": func(codex, _ string) map[string]any {
		return map[string]any{"scratch": true, "command": []string{codex, "--yolo"}}
	},
	"rail-pane": func(codex, _ string) map[string]any {
		return map[string]any{"key": "k", "command": []string{codex, "--yolo"}}
	},
	"open-pane": func(codex, _ string) map[string]any {
		return map[string]any{"width": 80, "height": 24, "command": []string{codex, "--yolo"}}
	},
	"run-command": func(codex, _ string) map[string]any {
		return map[string]any{"command": "NewWindow", "args": []string{"x", codex, "--yolo"}}
	},
	"new-worktree": func(codex, repo string) map[string]any {
		return map[string]any{"repo": repo, "branch": "x", "new_branch": true, "command": []string{codex, "--yolo"}}
	},
	"fan": func(codex, repo string) map[string]any {
		return map[string]any{"count": 1, "agent": codex + " --yolo", "prompt": "x", "repo": repo}
	},
	"set-task-dispatch": func(string, string) map[string]any {
		return map[string]any{"action": "preset", "agent": "claude", "permission_mode": "bypassPermissions"}
	},
}

var startsNoAgent = map[string]string{
	"judge-fan":       "it calls start-agent for the caller",
	"agent-preset":    "it returns the parameters of a start and starts nothing",
	"place-agent":     "it picks a machine and starts nothing",
	"run":             "it types into a shell that is open",
	"exec":            "a shell line, as the caller can run itself",
	"pipe-pane":       "a shell line, as the caller can run itself",
	"verify-fan":      "a shell line, as the caller can run itself",
	"run-task-verify": "a shell line, as the caller can run itself",
}

func callerWithLevel(t *testing.T, level harness.PermissionLevel) (*Daemon, string) {
	t.Helper()
	d, sp, sess, a1 := childModeFixture(t)
	if _, _, err := sess.ApplyAgentReport(a1, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	changePane(t, sess, a1, func(w *WindowState) { w.AgentStart = &AgentStart{Harness: "claude-code", Level: level} })
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	return d, sp
}

// TestEveryVerbThatStartsAProgramHoldsItToTheCaller runs each verb that can
// start a program from a pane whose agent asks first, and has it start an agent
// that asks nothing. A new verb with a program in its parameters must be in one
// of the two tables.
//
// Negative control: without checkStart in startWindow, run-command starts it.
func TestEveryVerbThatStartsAProgramHoldsItToTheCaller(t *testing.T) {
	for verb, entry := range verbRegistry() {
		program := slices.ContainsFunc(entry.params, func(p verbParam) bool { return p.Type != "int" && slices.Contains(programParams, p.Name) })
		_, starts := startsProgram[verb]
		_, not := startsNoAgent[verb]
		if starts == not && (program || starts) || !program && not {
			t.Errorf("%s: takes a program %v. Put it in startsProgram, or in startsNoAgent with the reason", verb, program)
		}
	}
	for verb, params := range startsProgram {
		t.Run(verb, func(t *testing.T) {
			for _, level := range []harness.PermissionLevel{harness.PermissionAsk, harness.PermissionFull} {
				_, sp := callerWithLevel(t, level)
				p := params(filepath.Join(fakeAgentBin(t), "codex"), testutil.GitRepo(t))
				if _, named := p["name"]; !named && slices.ContainsFunc(verbRegistry()[verb].params, func(p verbParam) bool { return p.Name == "session" }) {
					p["session"] = "a"
				}
				if slices.ContainsFunc(verbRegistry()[verb].params, func(p verbParam) bool { return p.Name == "ready_timeout" }) {
					p["ready_timeout"] = 200
				}
				got := callP(dialVerb(t, sp), t, verb, p)
				refused := strings.Contains(jsonParams(got), "permission mode") && got["error"] != nil
				if want := level == harness.PermissionAsk; refused != want || !want && got["error"] != nil {
					t.Errorf("from an agent that %s: %v", level, got)
				}
			}
		})
	}
}

// TestTheClientCommandHoldsAProgramToTheCaller: the client protocol has its own
// NewWindow, and a second way for a window that takes no focus.
func TestTheClientCommandHoldsAProgramToTheCaller(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		for _, level := range []harness.PermissionLevel{harness.PermissionAsk, harness.PermissionFull} {
			_, sp := callerWithLevel(t, level)
			conn, err := net.DialTimeout("unix", sp, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			msg, err := NewMessage(MsgExecuteCommand, &ExecuteCommandPayload{
				SessionName: "a", CommandType: "NewWindow", RequestID: "r1", FocusIfShown: quiet, Workspace: 3,
				Args: []string{"x", filepath.Join(fakeAgentBin(t), "codex"), "--yolo"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := WriteMessage(conn, msg); err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			resp, err := ReadMessage(conn)
			if err != nil {
				t.Fatal(err)
			}
			var res CommandResultPayload
			if resp.Type != MsgCommandResult || resp.ParsePayload(&res) != nil {
				t.Fatalf("the answer has type %d", resp.Type)
			}
			if want := level == harness.PermissionFull; res.Success != want || !want && !strings.Contains(res.Message, "permission mode") {
				t.Errorf("from an agent that %s, without focus %v: %+v", level, quiet, res)
			}
		}
	}
}

// TestAnAgentBehindTheProtocolProgramIsHeldToTheCaller: tuios runs a protocol
// agent under a program of its own, with the command line of the agent after it.
func TestAnAgentBehindTheProtocolProgramIsHeldToTheCaller(t *testing.T) {
	_, sp := callerWithLevel(t, harness.PermissionAsk)
	got := callP(dialVerb(t, sp), t, "new-window", map[string]any{
		"session": "a", "command": []string{"tuios", protocolCommand, "acp", "--", filepath.Join(fakeAgentBin(t), "codex"), "--yolo"},
	})
	if got["error"] == nil || !strings.Contains(jsonParams(got), "permission mode") {
		t.Errorf("an agent that asks first started one that asks nothing: %v", got)
	}
}

// TestNoWordHidesTheAgentOfACommand: only the command line that tuios writes
// itself hides an agent behind its protocol program. Every other command is
// checked as it stands.
//
// Negative control: when any second word agent-proto counts as the program of
// tuios, codex starts with --yolo.
func TestNoWordHidesTheAgentOfACommand(t *testing.T) {
	_, sp := callerWithLevel(t, harness.PermissionAsk)
	codex := filepath.Join(fakeAgentBin(t), "codex")
	for _, command := range [][]string{
		{codex, protocolCommand, "--yolo"},
		{codex, protocolCommand, "--yolo", "--", "vim"},
		{codex, "--yolo", protocolCommand},
		{"tuios", protocolCommand, "--protocol", "codex", codex, "--yolo"},
		{"tuios", protocolCommand, "--protocol", "codex", "--cwd", "--", codex, "--", "--yolo"},
		{"tuios", "--debug", protocolCommand, "--protocol", "codex", "--", codex, "--yolo"},
		{"tuios", protocolCommand, "--protocol=codex", "--", "tuios", protocolCommand, "--protocol", "codex", "--", codex, "--yolo"},
	} {
		for verb, extra := range map[string]map[string]any{"new-window": {}, "split-window": {"direction": "vertical"}} {
			p := map[string]any{"session": "a", "command": command}
			maps.Copy(p, extra)
			got := callP(dialVerb(t, sp), t, verb, p)
			if got["error"] == nil || !strings.Contains(jsonParams(got), "permission mode") {
				t.Errorf("%s %q started: %v", verb, command[1:], got)
			}
		}
	}
	got := callP(dialVerb(t, sp), t, "new-window", map[string]any{"session": "a", "command": []string{"sh", "-c", "sleep 60", protocolCommand}})
	if got["error"] != nil {
		t.Errorf("a command that starts no agent was refused: %v", got)
	}
}

// TestABoardHoldsItsAgentsToTheOneThatSetIt has an agent that asks first set a
// board to auto. A card can name another agent, and a program can start one
// later, so the pane of the board keeps the limit of the agent.
//
// Negative control: without Limit in the preset, codex starts in its default
// mode in a pane with no limit.
func TestABoardHoldsItsAgentsToTheOneThatSetIt(t *testing.T) {
	t.Setenv("PATH", fakeAgentBin(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
	repo := testutil.GitRepo(t)
	t.Chdir(repo)
	d, sp := callerWithLevel(t, harness.PermissionAsk)
	d.dispatchReady = 200 * time.Millisecond
	d.dispatch.file.write = func(string, []byte) error { return nil }
	sess := d.manager.GetSession("a")
	if root, err := worktree.Root(d.autoFolder(sess)); err != nil || root != repo {
		t.Fatalf("the board would work in %s, want the repository of the test: %v", root, err)
	}
	result(t, callP(dialVerb(t, sp), t, "add-task", map[string]any{"session": "a", "title": "x", "harness": "codex"}))
	result(t, callP(dialVerb(t, sp), t, "set-task-dispatch", map[string]any{"session": "a", "action": "preset", "agent": "claude", "permission_mode": "plan"}))
	d.dispatch.mu.Lock()
	var board string
	var preset DispatchPreset
	for k, b := range d.dispatch.f.Boards {
		board, preset, b.Mode = k, *b.Preset, DispatchAuto
	}
	d.dispatch.mu.Unlock()
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	go d.autoStart(autoCard{sess: sess, board: board, id: "t1", title: "x", harness: "codex"}, "codex", preset, PlaceAnswer{})
	var pane *WindowState
	for end := time.Now().Add(20 * time.Second); pane == nil && time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		for _, s := range d.manager.AllSessions() {
			for _, w := range s.GetState().Windows {
				if w.AgentStart != nil && w.AgentStart.Harness == "codex" {
					pane = &w
				}
			}
		}
	}
	if pane == nil {
		t.Fatal("the board started no codex")
	}
	if pane.OpenerLimit == nil || pane.OpenerLimit.Level != harness.PermissionAsk || pane.AgentStart.Level > harness.PermissionAsk {
		t.Errorf("the board started codex as %+v, in a pane with the limit %+v", pane.AgentStart, pane.OpenerLimit)
	}
}

// TestABoardIsHeldOnlyWhenItsPresetWasChecked: a plugin is not held to the mode
// of an agent above it, so tuios takes a wide preset from it. The board must
// then start that preset.
//
// Negative control: with the limit of every caller in the preset, each start of
// the board is refused.
func TestABoardIsHeldOnlyWhenItsPresetWasChecked(t *testing.T) {
	d, _, _, _ := childModeFixture(t)
	agent := exec.Command(filepath.Join(fakeAgentBin(t), "claude"), "--permission-mode", "default")
	agent.Env = append(os.Environ(), "TUIOS_TEST_CALL_SOCKET=none", "TUIOS_TEST_CALL_LEAVES="+strconv.Itoa(os.Getpid()))
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Process.Kill(); _ = agent.Wait() })
	eventually(t, "the command line of the agent", 10*time.Second, func() bool {
		return slices.Contains(readProcessInfo(agent.Process.Pid).argv, "--permission-mode")
	})
	_, _, start, live := readProcLink(agent.Process.Pid)
	cs := &connState{clientID: "plugin", peerPID: agent.Process.Pid, peerStart: start, peerStartOK: live, done: make(chan struct{})}
	cs.pluginBound.Store(new("p"))
	if o := d.openerOf(cs); o.limit == nil || o.limit.Level != harness.PermissionAsk || o.holds != nil {
		t.Fatalf("the plugin opens panes as %+v, want the limit of claude and no hold", o)
	}
	params := json.RawMessage(`{"session":"a","action":"preset","agent":"claude","permission_mode":"bypassPermissions"}`)
	if _, verr := d.verbSetTaskDispatch(cs, params); verr != nil {
		t.Fatal(verr.Message)
	}
	d.dispatch.mu.Lock()
	defer d.dispatch.mu.Unlock()
	if len(d.dispatch.f.Boards) != 1 {
		t.Fatalf("%d boards have a preset, want 1", len(d.dispatch.f.Boards))
	}
	for _, b := range d.dispatch.f.Boards {
		if b.Preset == nil || b.Preset.PermissionMode != "bypassPermissions" || b.Preset.Limit != nil {
			t.Errorf("the board has the preset %+v, want bypassPermissions with no limit", b.Preset)
		}
	}
}

// TestAHostedPaneIsHeldToTheAgentThatOpenedIt: open-pane gives a pane that is in
// no session, so its record keeps the limit.
func TestAHostedPaneIsHeldToTheAgentThatOpenedIt(t *testing.T) {
	for _, level := range []harness.PermissionLevel{harness.PermissionAsk, harness.PermissionFull} {
		d, sp, sess, a1 := childModeFixture(t)
		changePane(t, sess, a1, func(w *WindowState) { w.AgentStart = &AgentStart{Harness: "claude-code", Level: level} })
		var pane atomic.Pointer[string]
		d.hostedPeer = func(*connState) string {
			if id := pane.Load(); id != nil {
				return *id
			}
			return ""
		}
		d.setApprovalPeer(func(*connState) (bool, string) {
			if pane.Load() != nil {
				return true, ""
			}
			return true, a1
		})
		opened := result(t, callP(dialVerb(t, sp), t, "open-pane", map[string]any{"width": 80, "height": 24, "command": []string{"sh"}}))
		id, _ := opened["pane"].(string)
		pane.Store(&id)
		got := callP(dialVerb(t, sp), t, "start-agent", map[string]any{
			"session": "a", "agent": filepath.Join(fakeAgentBin(t), "codex"), "args": []string{"--yolo"}, "ready_timeout": 200,
		})
		if refused := got["error"] != nil; refused != (level == harness.PermissionAsk) {
			t.Errorf("in a pane of an agent that %s: %v", level, got)
		}
	}
}

// TestAPaneOpensInOnePlace: startWindow checks the mode of every program, so
// nothing else in the daemon opens a pane with one.
func TestAPaneOpensInOnePlace(t *testing.T) {
	allowed := map[string][]string{
		"AddDaemonWindowWith": {"startWindow", "AddDaemonWindow"},
		"AddDaemonWindow":     nil,
		"registerHostedPane":  {"verbOpenPane"},
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				callers, watched := allowed[sel.Sel.Name]
				if !watched {
					return true
				}
				found++
				if !slices.Contains(callers, fn.Name.Name) {
					t.Errorf("%s in %s calls %s. Open the pane with startWindow, which checks the mode of the program", fn.Name.Name, name, sel.Sel.Name)
				}
				return true
			})
		}
	}
	if found < 3 {
		t.Fatalf("found %d calls, so the scan is broken", found)
	}
}
