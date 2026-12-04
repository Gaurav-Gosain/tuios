//go:build linux

package herdrplugin

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"golang.org/x/sys/unix"
)

// TestOwnerForgetsAnEmptiedGroup is the pid reuse case from the review of
// #956, as a security boundary test. A native plugin's command runs under
// the reaper, which leads session S. The command leaves a child and exits:
// the session is still the plugin's. The child ends, and the reaper exits.
// Then a stranger gets pid S and daemonizes the usual way: setsid, fork,
// the leader exits. Its child is in session S, and pid S is free. Unless
// the runner dropped the entry when the reaper exited, Owner counts the
// stranger as the plugin.
//
// Reusing a pid on purpose needs a pid namespace of its own, so the test
// runs itself again as pid 1 under unshare, and skips where user namespaces
// are not allowed.
func TestOwnerForgetsAnEmptiedGroup(t *testing.T) {
	if os.Getpid() != 1 {
		if os.Getenv("TUIOS_TEST_PIDNS") != "" {
			t.Fatal("unshare did not make this process pid 1")
		}
		skip := t.Skipf
		if os.Getenv("CI") != "" {
			skip = t.Fatalf
		}
		unshare, err := exec.LookPath("unshare")
		if err != nil {
			skip("needs unshare")
			return
		}
		cmd := exec.Command(unshare, "-Urpf", "--mount-proc", os.Args[0], "-test.run=^TestOwnerForgetsAnEmptiedGroup$", "-test.v")
		cmd.Env = append(os.Environ(), "TUIOS_TEST_PIDNS=1")
		out, err := cmd.CombinedOutput()
		switch {
		case strings.Contains(string(out), "--- FAIL"):
			t.Fatalf("in a pid namespace:\n%s", out)
		case err != nil || !strings.Contains(string(out), "--- PASS: TestOwnerForgetsAnEmptiedGroup"):
			skip("the test did not run in a pid namespace: %v\n%s", err, out)
			return
		}
		t.Logf("in a pid namespace:\n%s", out)
		return
	}

	r := NewRunner()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r.Reaper = []string{self, ReaperArg}
	p := &Plugin{PluginID: "e2e.admin", Format: FormatTuios, PluginRoot: t.TempDir()}
	if _, perr := r.Start(Job{Plugin: p, Command: []string{"sh", "-c", "sleep 2 & exit 0"}}); perr != nil {
		t.Fatal(perr)
	}
	sid := 0
	r.mu.Lock()
	for s := range r.owners {
		sid = s
	}
	r.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	if got := r.Owner(sid); got != p {
		t.Fatalf("while the command's child runs, session %d belongs to %v, want the plugin", sid, got)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		r.mu.Lock()
		_, kept := r.owners[sid]
		r.mu.Unlock()
		if !kept {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("the entry of session %d outlived the reaper", sid)
			break
		}
	}

	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat("/proc/" + strconv.Itoa(sid)); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the reaper (pid %d) was not reaped", sid)
		}
	}

	pidFile := filepath.Join(t.TempDir(), "child")
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := startAt(sid, []string{sh, "-c", "sleep 30 </dev/null >/dev/null 2>&1 & echo $! >" + pidFile}); err != nil {
		t.Fatalf("start the stranger as pid %d: %v", sid, err)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	child, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	defer func() { _ = syscall.Kill(child, syscall.SIGKILL) }()
	if got := sessionOf(t, child); got != sid {
		t.Fatalf("the stranger's daemon (pid %d) is in session %d, want %d", child, got, sid)
	}
	if got := r.Owner(sid); got != nil {
		t.Errorf("a stranger's daemon (pid %d, session %d) is counted as plugin %s", child, sid, got.PluginID)
	}
}

func startAt(want int, argv []string) error {
	path, err := syscall.BytePtrFromString(argv[0])
	if err != nil {
		return err
	}
	args, err := syscall.SlicePtrFromStrings(argv)
	if err != nil {
		return err
	}
	env := []*byte{nil}
	tid := []int32{int32(want)}
	ca := cloneArgs{exitSignal: uint64(syscall.SIGCHLD), setTID: uint64(uintptr(unsafe.Pointer(&tid[0]))), setTIDSize: 1}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	all, old := ^uint64(0), uint64(0)
	if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, 2, uintptr(unsafe.Pointer(&all)), uintptr(unsafe.Pointer(&old)), 8, 0, 0); e != 0 {
		return e
	}
	pid, _, e := syscall.RawSyscall(unix.SYS_CLONE3, uintptr(unsafe.Pointer(&ca)), unsafe.Sizeof(ca), 0)
	if pid == 0 && e == 0 {
		syscall.RawSyscall(syscall.SYS_SETSID, 0, 0, 0)
		syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, 2, uintptr(unsafe.Pointer(&old)), 0, 8, 0, 0)
		syscall.RawSyscall(syscall.SYS_EXECVE, uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&args[0])), uintptr(unsafe.Pointer(&env[0])))
		syscall.RawSyscall(syscall.SYS_EXIT_GROUP, 127, 0, 0)
	}
	_, _, _ = syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, 2, uintptr(unsafe.Pointer(&old)), 0, 8, 0, 0)
	runtime.KeepAlive(tid)
	if e != 0 {
		return e
	}
	if int(pid) != want {
		return errfmt.Errorf("got pid %d", pid)
	}
	var ws syscall.WaitStatus
	if _, err := syscall.Wait4(want, &ws, 0, nil); err != nil {
		return err
	}
	if !ws.Exited() || ws.ExitStatus() != 0 {
		return errfmt.Errorf("the stranger ended with %v", ws)
	}
	return nil
}

type cloneArgs struct {
	flags, pidfd, childTID, parentTID, exitSignal, stack, stackSize, tls, setTID, setTIDSize uint64
}

func sessionOf(t *testing.T, pid int) int {
	t.Helper()
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	sid, _ := strconv.Atoi(f[3])
	return sid
}
