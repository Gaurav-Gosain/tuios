//go:build linux

package session

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestForegroundGroupStaysInTheGroup pins the boundary of the walk: a child in
// another process group is a background job or a daemon the wrapper started,
// not what the pane runs in the foreground, and the walk never yields it.
func TestForegroundGroupStaysInTheGroup(t *testing.T) {
	if _, err := os.Stat("/proc/self/task"); err != nil {
		t.Skip("no procfs")
	}
	cmd := exec.Command("sh", "-c", "sleep 1000 & setsid sleep 1000 & wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start the tree: %v", err)
	}
	leader := cmd.Process.Pid
	t.Cleanup(func() {
		for _, child := range readChildren(leader) {
			if p, err := os.FindProcess(child); err == nil {
				_ = p.Kill()
			}
		}
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	settled := func() (bool, string) {
		var in []string
		out := 0
		for _, child := range readChildren(leader) {
			if readPGRP(child) == leader {
				in = append(in, readComm(child))
			} else {
				out++
			}
		}
		state := fmt.Sprintf("in the group %q, outside it %d", in, out)
		return len(in) == 1 && in[0] == "sleep" && out == 1, state
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		ok, state := settled()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the process tree did not settle within 5s: %s", state)
		}
		time.Sleep(10 * time.Millisecond)
	}

	var got []foregroundInfo
	for member := range foregroundGroup(leader, agentGroupWalkLimit, agentGroupWalkDepth) {
		got = append(got, member)
	}
	if len(got) != 1 {
		t.Fatalf("the walk yielded %d members, want exactly the one in the leader's process group: %+v", len(got), got)
	}
	if got[0].comm != "sleep" || got[0].depth != 1 {
		t.Fatalf("member = %+v, want the in-group sleep at depth 1", got[0])
	}
}

// TestALiveAgentIsKnownAfterItsProgramFileMoves runs a program named agy,
// renames its file as the updater of Antigravity does, and then deletes it.
func TestALiveAgentIsKnownAfterItsProgramFileMoves(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	data, err := os.ReadFile(bash)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	agy := filepath.Join(bin, "agy")
	if err := os.WriteFile(agy, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(agy)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start the copy: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	known := func(when string) {
		t.Helper()
		info := readProcessInfo(cmd.Process.Pid)
		if info.comm != "agy" {
			t.Skipf("the copy runs as %q", info.comm)
		}
		if d, ok := newAgentMatcher(nil).identifyDetail(info); !ok || d.harness != "antigravity" {
			t.Errorf("%s: identified as %q (%v) from exe %q", when, d.harness, ok, info.exe)
		}
	}
	known("as started")
	old := agy + ".1798010452841788914.old"
	if err := os.Rename(agy, old); err != nil {
		t.Fatal(err)
	}
	known("renamed")
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	known("deleted")
}

// TestExecveIntoAnotherProgramLosesKeptIdentity starts a valid agent (bin/agy),
// records it in keptIdentities, and triggers execve into a different binary
// outside bin/ (other/agy) with the same PID, StartTime, comm and argv.
//
// Negative control: without checking /proc/<pid>/exe inode in keptIdentities,
// other/agy keeps the antigravity identity because execve preserves PID and
// StartTime.
func TestExecveIntoAnotherProgramLosesKeptIdentity(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	bashBytes, err := os.ReadFile(bash)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	otherDir := filepath.Join(root, "other")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goodAgy := filepath.Join(binDir, "agy")
	evilAgy := filepath.Join(otherDir, "agy")
	if err := os.WriteFile(goodAgy, bashBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evilAgy, bashBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	flagFile := filepath.Join(root, "go")
	arg := `while [ ! -e "` + flagFile + `" ]; do sleep 0.02; done; if [ -z "$SWITCHED" ]; then export SWITCHED=1; exec -a agy "` + evilAgy + `" -c "$1" _ "$1"; fi; sleep 60; true`
	cmd := exec.Command(goodAgy, "-c", arg, "_", arg)
	cmd.Args[0] = "agy"
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	pid := cmd.Process.Pid
	m := newAgentMatcher(nil)
	eventually(t, "good agy is identified", 5*time.Second, func() bool {
		info := readProcessInfo(pid)
		info.pid = pid
		d, ok := m.identifyDetail(info)
		return ok && d.harness == "antigravity"
	})
	if err := os.WriteFile(flagFile, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "process execed into other/agy", 5*time.Second, func() bool {
		return readProcessInfo(pid).exe == evilAgy
	})
	info := readProcessInfo(pid)
	info.pid = pid
	if d, ok := m.identifyDetail(info); ok {
		t.Errorf("other binary %q kept identity %q after execve", info.exe, d.harness)
	}
}
