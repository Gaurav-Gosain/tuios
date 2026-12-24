//go:build linux

package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func TestHarnessProcessIdentity(t *testing.T) {
	for _, action := range []string{"exit 0", "exec sleep 30", "kill -STOP $$"} {
		t.Run(action, func(t *testing.T) {
			cmd := exec.Command("sh", "-c", "read line; "+action)
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			h := readHarnessProc(cmd.Process.Pid)
			if !h.timed || h.exited() {
				t.Fatal("missing live process")
			}
			if _, err := in.Write([]byte("go\n")); err != nil {
				t.Fatal(err)
			}
			eventually(t, "process can no longer report work", 3*time.Second, h.exited)
			if _, ok := procinfo.StartTime(h.pid); !ok {
				t.Fatal("process should still have a start time")
			}
		})
	}
}

func TestReusedHarnessPID(t *testing.T) {
	s, id := bareSessionWithWindow(t)
	h := readHarnessProc(os.Getpid())
	old := h
	old.start--
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.agentHarnessPIDs = map[string]harnessProc{id: old}
	s.setAgentHarnessPID(id, h.pid, true, false)
	if got := s.agentHarnessPIDs[id]; got != h {
		t.Fatalf("reused pid kept stale identity: %+v", got)
	}
}

func TestCommandOfDirectAgent(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s := makeSessionWithWindow(t, d, "direct")
	w := s.GetState().Windows[0]
	p := s.GetPTY(w.PTYID)
	runInPane(t, d, s, w.ID, "exec bash -c \"exec -a claude bash -c 'sleep 600 & wait'\"")
	eventually(t, "direct agent has a running command", 5*time.Second, func() bool {
		return runningCommand(p, readHarnessProc(p.ShellPID()), "sleep 600")
	})
}

// TestAnAgentReportsThroughACommand: the shell of an agent may report for its
// pane, an agent that runs inside it may not, and a program that Node started
// is the same agent as its launcher.
func TestAnAgentReportsThroughACommand(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip(err)
	}
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	dir := t.TempDir()
	put := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pid := func(name string) int {
		t.Helper()
		n := 0
		eventually(t, name+" runs", 10*time.Second, func() bool {
			b, _ := os.ReadFile(filepath.Join(dir, name))
			n, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			return n > 1
		})
		return n
	}
	tool := func(name string) string {
		return put(name+".sh", "echo $$ > "+filepath.Join(dir, name)+"\nsleep 600\n:\n")
	}
	for _, name := range []string{"codex", "claude"} {
		nested := put("nested-"+name, "bash "+tool("inner-"+name)+"\n:\n")
		agent := put("agent-"+name, "bash "+tool("own-"+name)+" &\n(exec -a "+name+" bash "+nested+") &\nwait\n")
		s := makeSessionWithWindow(t, d, "command-"+name)
		w := s.GetState().Windows[0]
		runInPane(t, d, s, w.ID, "exec bash -c 'exec -a claude bash "+agent+"'")
		own, inner := pid("own-"+name), pid("inner-"+name)
		for _, owned := range []bool{false, true} {
			if owned {
				r := AgentReport{State: AgentStateWorking, Harness: "claude-code", SessionID: "outer", HarnessPID: s.GetPTY(w.PTYID).ShellPID(), HarnessIsCaller: true}
				if _, ok, err := s.ApplyAgentReport(w.ID, r); err != nil || !ok {
					t.Fatalf("the report of the agent: %v, %v", ok, err)
				}
			}
			if d.harnessOutsidePane(&connState{peerPID: own}, s, w.ID, 0, "") {
				t.Errorf("owner known %v: a command of the agent could not report for its pane", owned)
			}
			if owned && d.harnessOutsidePane(&connState{peerPID: inner}, s, w.ID, 0, "outer") {
				t.Error("a hook of the pane's own conversation was refused")
			}
			if !d.harnessOutsidePane(&connState{peerPID: inner}, s, w.ID, 0, "inner") {
				t.Errorf("owner known %v: a command of a nested %s reported for the pane", owned, name)
			}
		}
	}

	image, err := os.ReadFile(bash)
	if err != nil {
		t.Skip(err)
	}
	node := put("node", string(image))
	codex := put("real.sh", "echo $$ > "+filepath.Join(dir, "codex")+"\nsleep 600\n:\n")
	launcher := put("node_modules/@openai/codex/bin/codex.js", "(exec -a codex bash "+codex+") &\nwait\n")
	s := makeSessionWithWindow(t, d, "launcher")
	w := s.GetState().Windows[0].ID
	runInPane(t, d, s, w, "exec "+node+" "+launcher)
	real := pid("codex")
	for _, harnessPID := range []int{real, 0} {
		if d.harnessOutsidePane(&connState{peerPID: real}, s, w, harnessPID, "") {
			t.Errorf("harness pid %d: a report of a Codex that Node started was refused", harnessPID)
		}
	}
}
