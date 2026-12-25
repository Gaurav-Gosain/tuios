//go:build linux

package procprio

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func scoreOf(pid int) (int, error) {
	proc, err := os.OpenRoot("/proc/" + strconv.Itoa(pid))
	if err != nil {
		return 0, err
	}
	defer func() { _ = proc.Close() }()
	return readOOMScore(proc)
}

func protectTest(t *testing.T, logf func(string, ...any)) (own, child int) {
	t.Helper()
	before, err := scoreOf(os.Getpid())
	if err != nil {
		t.Skipf("no oom_score_adj: %v", err)
	}
	write, unit, scopes, root := writeOOMScore, oomUnit, oomScopes, cgroupRoot
	oomUnit, oomScopes = func() string { return "" }, func(...int) []string { return nil }
	t.Cleanup(func() {
		looksEnd(t)
		writeOOMScore, oomUnit, oomScopes, cgroupRoot = write, unit, scopes, root
		childOOM.Store(0)
		oom = oomLog{}
		if self, err := os.OpenRoot("/proc/self"); err == nil {
			_ = write(self, before)
			_ = self.Close()
		}
	})
	own, child, ok := protect(logf)
	if !ok || child <= own {
		t.Fatalf("protect gave %d and %d, %v", own, child, ok)
	}
	return own, child
}

func looksEnd(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		oomNext.mu.Lock()
		runs := oomNext.runs
		oomNext.mu.Unlock()
		if !runs {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the looks behind the starts do not end")
		}
	}
}

func wantScore(t *testing.T, who string, pid, want int) {
	t.Helper()
	if got, err := scoreOf(pid); err != nil || got != want {
		t.Errorf("%s has %d, want %d (%v)", who, got, want, err)
	}
}

func leaveBehind(t *testing.T, command string) (shell *exec.Cmd, left func() int) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "pid")
	shell = exec.Command("sh", "-c", command+" >/dev/null 2>&1 & echo $! > "+out)
	shell.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return shell, func() int {
		t.Helper()
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		return pid
	}
}

// TestABackgroundChildOfAFastShellHasTheHigherScore: a shell starts a program
// in the background and ends before the daemon looks at it, so nothing leads
// from the shell to the program any more. The start callback waits for the
// shell, which makes the order certain. The daemon keeps its own value during
// the start and after it.
func TestABackgroundChildOfAFastShellHasTheHigherScore(t *testing.T) {
	own, child := protectTest(t, t.Logf)
	cmd, left := leaveBehind(t, "sleep 60")
	err := StartWith(cmd, func() error {
		wantScore(t, "in the start, the daemon", os.Getpid(), own)
		return cmd.Run()
	})
	if err != nil {
		t.Fatal(err)
	}
	looksEnd(t)
	wantScore(t, "the background program", left(), child)
	wantScore(t, "after the start, the daemon", os.Getpid(), own)
}

// TestTheUnitOfTheDaemonGivesOnlyWhatLeftAPane: the unit of the daemon lists a
// program that left its session and its parent, and it gets the value of a
// child. The unit also lists the daemon, a helper that the daemon started for
// itself, such as the keeper or the phone server, and a second tuios daemon with
// its pane. They keep their value. The list is a file of the test, and the
// cgroup that each process reports is the real one.
func TestTheUnitOfTheDaemonGivesOnlyWhatLeftAPane(t *testing.T) {
	own, child := protectTest(t, t.Logf)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	raw, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(t.TempDir(), "tuios.prev")
	if err := os.WriteFile(second, raw, 0o700); err != nil { //nolint:gosec // the test runs it
		t.Fatal(err)
	}
	run := func(command string) int {
		cmd, left := leaveBehind(t, command)
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		return left()
	}
	left := run("setsid sleep 60")
	daemon := run("setsid " + second + " -c 'sleep 60; :'")
	helper := exec.Command("sleep", "60")
	helper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = helper.Process.Kill(); _ = helper.Wait() })
	var pane int
	for deadline := time.Now().Add(10 * time.Second); pane == 0; time.Sleep(time.Millisecond) {
		if proc, err := os.OpenRoot("/proc/" + strconv.Itoa(daemon)); err == nil {
			if exe, _ := proc.Readlink("exe"); exe == second {
				for _, pane = range childrenOf(proc, daemon) {
				}
			}
			_ = proc.Close()
		}
		if time.Now().After(deadline) {
			t.Fatal("the second daemon has no pane")
		}
	}
	t.Cleanup(func() { _ = syscall.Kill(pane, syscall.SIGKILL) })

	group, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	unit, ok := strings.CutPrefix(strings.TrimSpace(string(group)), "0::")
	if !ok {
		t.Skip("no cgroup v2")
	}
	cgroupRoot = t.TempDir()
	if err := os.MkdirAll(cgroupRoot+unit, 0o700); err != nil {
		t.Fatal(err)
	}
	list := fmt.Sprintln(os.Getpid(), helper.Process.Pid, daemon, pane, left)
	if err := os.WriteFile(cgroupRoot+unit+"/cgroup.procs", []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	oomUnit = func() string { return unit }

	cmd := exec.Command("sleep", "60")
	if err := Start(cmd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	wantScore(t, "the child, when its start returns", cmd.Process.Pid, child)
	looksEnd(t)
	wantScore(t, "what left a pane", left, child)
	wantScore(t, "the daemon", os.Getpid(), own)
	wantScore(t, "a helper of the daemon", helper.Process.Pid, own)
	wantScore(t, "the second daemon", daemon, own)
	wantScore(t, "the pane of the second daemon", pane, own)
}

// TestAReusedNumberIsNotHit: the number of a child names another process when
// the daemon opens it. The parent, the session, the group and the cgroup of that
// process are not the ones of the pane, so it keeps its value.
func TestAReusedNumberIsNotHit(t *testing.T) {
	own, child := protectTest(t, t.Logf)
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	r := oomRaise{want: child, self: os.Getpid(), seen: map[int]bool{}}
	r.tree(pid, os.Getpid()+1, false)
	wantScore(t, "a process with another parent", pid, own)
	r.tree(pid, os.Getpid(), false)
	wantScore(t, "the child", pid, child)
}

// TestRaiseFindsAProcessBornWhileItLooks: a process joins the group with the old
// value after the daemon read the list of the group. The write of the value of
// the second process, which is in that list, is the moment that starts it.
func TestRaiseFindsAProcessBornWhileItLooks(t *testing.T) {
	_, child := protectTest(t, t.Logf)
	program := func(group int) int {
		cmd := exec.Command("sleep", "60")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: group}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd.Process.Pid
	}
	first := program(0)
	second := program(first)
	write, writes, late := writeOOMScore, 0, 0
	writeOOMScore = func(proc *os.Root, score int) error {
		if writes++; writes == 2 {
			late = program(first)
		}
		return write(proc, score)
	}
	Raise(first)
	wantScore(t, "the first process", first, child)
	wantScore(t, "the second process", second, child)
	wantScore(t, "the late process", late, child)
}

// TestARefusedScoreIsLoggedOnce: the system refuses each write after the
// daemon set its own value. The child runs, and the log has one line.
func TestARefusedScoreIsLoggedOnce(t *testing.T) {
	var lines []string
	protectTest(t, func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) })
	writeOOMScore = func(*os.Root, int) error { return os.ErrPermission }
	for range 2 {
		cmd := exec.Command("sleep", "60")
		if err := Start(cmd); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	looksEnd(t)
	if len(lines) != 1 || !strings.Contains(lines[0], "refused") || !strings.Contains(lines[0], "permission denied") {
		t.Errorf("the log has %q, want one line about the refusal", lines)
	}
}
