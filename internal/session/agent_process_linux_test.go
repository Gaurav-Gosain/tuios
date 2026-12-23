//go:build linux

package session

import (
	"os"
	"os/exec"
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
