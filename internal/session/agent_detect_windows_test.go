//go:build windows

package session

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
)

// TestForegroundReadsAConsoleTreeOnWindows opens panes on a pseudo console
// the way the daemon does and reads them back through the detector's own
// functions, against the real process table.
//
// The first pane runs cmd.exe, which runs a nested cmd.exe, which runs
// ping.exe: the leader must be ping, reached through the nested shell, with
// its comm, exe and argv read and the row label naming it. Processes then
// started as the root's children with no console, a hidden console of their
// own and a new console must not take the pane, though each is newer than
// the nested shell. One started with the root's console must, which shows the
// three were passed over for their console and not missed. Listed with
// another creation time, that child's pid reads as another process. Killed,
// it is passed over by the probe against the table that still lists it, both
// while a handle keeps its process object and once its pid is free, and then
// it reads as nothing. A second pane runs ping.exe itself, which leads its
// pane though it starts a child on its console, and a third runs an idle
// cmd.exe, which holds its console with a detached child beside it. That pane
// is read once the shell has attached to its console and the child reads
// none: until a process attaches, it reads the process that created it as
// its host, and this process creates both.
//
// Cut the console comparison in consoleChild and the detached children take
// the pane. Cut the descent in consoleLeader and the nested cmd leads. Cut
// rule 1 and the child of the pane started on ping leads. Cut the ".exe"
// strip in processInfo and the comm check fails. Cut the creation time
// comparison in probeProcess and the reused pid probes alive. Cut the exit
// time check and the killed child, held open, leads. Read an exited pid as
// unreadable in probeProcess and the gone child leads; keep the table's comm
// for it in processInfo and it reads as ping.
func TestForegroundReadsAConsoleTreeOnWindows(t *testing.T) {
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = "cmd.exe"
	}

	t.Run("a program behind a nested shell leads the pane", func(t *testing.T) {
		root := openConsolePane(t, comspec, "/d", "/c", "cmd.exe", "/d", "/c", "ping", "-n", "60", "127.0.0.1")
		leader := waitLeader(t, root, "ping")

		info := readProcessInfo(leader)
		if info.comm == "" || !strings.EqualFold(info.comm, "ping") {
			t.Errorf("comm = %q, want PING.EXE's image name without .exe", info.comm)
		}
		if !strings.HasSuffix(strings.ToLower(info.exe), `\ping.exe`) {
			t.Errorf("exe = %q, want the full path of ping.exe", info.exe)
		}
		if len(info.argv) == 0 || agentBaseName(info.argv[0]) != "ping" || !slices.Contains(info.argv, "127.0.0.1") {
			t.Errorf("argv = %q, want ping's command line", info.argv)
		}
		table, ok := currentProcTable()
		if !ok {
			t.Fatal("the process table could not be read")
		}
		nested := table.procs[leader].ppid
		if !strings.EqualFold(table.procs[nested].name, "cmd.exe") || table.procs[nested].ppid != root {
			t.Errorf("ping's parent %d (%q, parent %d) is not the nested cmd.exe under the root %d",
				nested, table.procs[nested].name, table.procs[nested].ppid, root)
		}

		fg, running := foregroundProcess(root)
		if !running || fg.pid != leader || fg.group == nil {
			t.Errorf("foregroundProcess(%d) = pid %d, running %v; want ping %d", root, fg.pid, running, leader)
		}
		if label := foregroundCommand(fg, running, "cmd"); label != "ping" {
			t.Errorf("row label = %q, want ping", label)
		}
		var walked []string
		for p := range foregroundGroup(root, agentGroupWalkLimit, agentGroupWalkDepth) {
			walked = append(walked, strings.ToLower(p.comm)+"@"+strconv.Itoa(p.depth))
		}
		if !slices.Contains(walked, "cmd@1") || !slices.Contains(walked, "ping@2") {
			t.Errorf("the walk under the root = %v, want the nested cmd at 1 and ping at 2", walked)
		}

		// Children of the root that are not on its console, each newer than
		// the nested shell.
		off := map[string]uint32{
			"no console":           windows.DETACHED_PROCESS,
			"a hidden console":     windows.CREATE_NO_WINDOW,
			"a console of its own": windows.CREATE_NEW_CONSOLE,
		}
		for what, flags := range off {
			pid := startChildOf(t, root, flags).Process.Pid
			freshTable(t)
			if got, ok := readForegroundPGID(root); !ok || got != leader {
				t.Errorf("with a child on %s (%d), the leader = %d, %v; want ping %d", what, pid, got, ok, leader)
			}
			table, _ := currentProcTable()
			if !slices.Contains(table.children[root], pid) {
				t.Errorf("the child on %s (%d) is not listed under the root: %v", what, pid, table.children[root])
			}
		}

		// The positive half: a child on the root's console takes the pane. A
		// process attaches to its console as it starts, after CreateProcess
		// returns, and until then reads the pid of the process that created
		// it as its host, so the pane is read until it settles. The children
		// above are read at once: the root has attached by now, and a child
		// reads this process's pid, then none or a console of its own, never
		// the root's.
		child := startChildOf(t, root, 0)
		pid := child.Process.Pid
		waitLeaderIs(t, root, pid)
		table, ok = currentProcTable()
		if !ok {
			t.Fatal("the process table could not be read")
		}
		probe := func(p int) procProbe { return probeProcess(table, p) }

		// The same pid in a table that gives it another creation time is
		// another process: one that took the pid after the snapshot.
		reused := procTable{procs: maps.Clone(table.procs), children: table.children}
		row := reused.procs[pid]
		row.created++
		reused.procs[pid] = row
		if p := probeProcess(reused, pid); !p.readable || p.alive {
			t.Errorf("a pid listed with another creation time probes as %+v, want readable and not alive", p)
		}
		if info := processInfo(reused, pid); info.comm != "" || info.exe != "" || len(info.argv) != 0 {
			t.Errorf("a pid listed with another creation time reads as %+v, want nothing", info)
		}

		// Once the child exits, the table read while it ran still lists it,
		// and the probe passes over it: first while a handle keeps its
		// process object, then once no process has its pid.
		held, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
		if err != nil {
			t.Fatalf("open %d: %v", pid, err)
		}
		_ = child.Process.Kill()
		if ev, _ := windows.WaitForSingleObject(held, 5000); ev != windows.WAIT_OBJECT_0 {
			t.Fatalf("the child %d did not exit when killed", pid)
		}
		if got, ok := consoleLeader(table, root, probe); !ok || got != leader {
			t.Errorf("with its child exited and held open, the leader = %d, %v; want ping %d", got, ok, leader)
		}
		if info := processInfo(table, pid); info.comm != "" || info.exe != "" || len(info.argv) != 0 {
			t.Errorf("the exited child %d, held open, reads as %+v, want nothing", pid, info)
		}
		_ = windows.CloseHandle(held)
		_ = child.Wait()
		waitPidFreed(t, table, pid)
		if got, ok := consoleLeader(table, root, probe); !ok || got != leader {
			t.Errorf("with its child exited and gone, the leader = %d, %v; want ping %d", got, ok, leader)
		}
		if info := processInfo(table, pid); info.comm != "" || info.exe != "" || len(info.argv) != 0 {
			t.Errorf("the exited child %d reads as %+v, want nothing", pid, info)
		}
	})

	t.Run("a pane started on a program is its own leader", func(t *testing.T) {
		root := openConsolePane(t, "ping", "-n", "60", "127.0.0.1")
		child := startChildOf(t, root, 0).Process.Pid
		waitSameConsole(t, root, child)
		if got, ok := readForegroundPGID(root); !ok || got != root {
			t.Fatalf("readForegroundPGID(%d) = %d, %v; want the root", root, got, ok)
		}
		if fg, running := foregroundProcess(root); !running || !strings.EqualFold(fg.comm, "ping") {
			t.Errorf("foregroundProcess(%d) = %+v, %v; want ping", root, fg, running)
		}
	})

	t.Run("an idle shell holds its console", func(t *testing.T) {
		root := openConsolePane(t, comspec, "/d", "/q", "/k")
		waitDetached(t, root, startChildOf(t, root, windows.DETACHED_PROCESS).Process.Pid)
		if got, ok := readForegroundPGID(root); !ok || got != root {
			t.Fatalf("readForegroundPGID(%d) = %d, %v; want the shell", root, got, ok)
		}
		fg, running := foregroundProcess(root)
		if !running || fg.pid != root || fg.group != nil || foregroundCommand(fg, running, "cmd") != "" {
			t.Errorf("foregroundProcess(%d) = %+v, %v; want the shell at its prompt", root, fg, running)
		}
	})
}

// TestProcessTableIsSharedWhileFresh checks a table younger than
// processTableFresh answers every read, readForegroundPGID's and
// readProcessInfo's among them, which is what makes a detection pass one
// snapshot, and that a table that old is read again. freshForegroundPGID
// reads a new table whatever its age, and the reads after it share that one.
// Cut the age check in currentProcTable and the old table is kept; cut the
// cache and a second read reads its own table; have freshForegroundPGID read
// the cached table and it reads no new one.
func TestProcessTableIsSharedWhileFresh(t *testing.T) {
	freshTable(t)
	first, ok := currentProcTable()
	if !ok {
		t.Fatal("the process table could not be read")
	}
	again, _ := currentProcTable()
	if reflect.ValueOf(first.procs).Pointer() != reflect.ValueOf(again.procs).Pointer() {
		t.Error("a second read within processTableFresh read the table again")
	}
	readForegroundPGID(os.Getpid())
	readProcessInfo(os.Getpid())
	if after, _ := currentProcTable(); reflect.ValueOf(first.procs).Pointer() != reflect.ValueOf(after.procs).Pointer() {
		t.Error("readForegroundPGID or readProcessInfo read a table of their own")
	}
	processTable.Lock()
	processTable.at = processTable.at.Add(-processTableFresh)
	processTable.Unlock()
	later, _ := currentProcTable()
	if reflect.ValueOf(first.procs).Pointer() == reflect.ValueOf(later.procs).Pointer() {
		t.Error("a table processTableFresh old was kept")
	}
	freshForegroundPGID(os.Getpid())
	fresh, _ := currentProcTable()
	if reflect.ValueOf(later.procs).Pointer() == reflect.ValueOf(fresh.procs).Pointer() {
		t.Error("freshForegroundPGID read the cached table, or did not keep the one it read")
	}
}

// TestRefusedOpenKeepsTheTableName checks a process this user may not open
// still has its comm, from the table, and nothing that needs the handle. An
// ordinary user is refused the system's own processes; an administrator may
// be refused none, and then the test skips. Cut the ".exe" strip in
// processInfo and the comm keeps it.
func TestRefusedOpenKeepsTheTableName(t *testing.T) {
	freshTable(t)
	table, ok := currentProcTable()
	if !ok {
		t.Fatal("the process table could not be read")
	}
	checked := 0
	for pid, row := range table.procs {
		h, err := openProcess(pid)
		if err == nil {
			_ = windows.CloseHandle(h)
			continue
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			continue
		}
		info := processInfo(table, pid)
		if info.comm == "" || !strings.HasPrefix(row.name, info.comm) || strings.HasSuffix(strings.ToLower(info.comm), ".exe") ||
			info.exe != "" || len(info.argv) != 0 {
			t.Errorf("pid %d (%q), refused: read %+v, want its image name without .exe and nothing else", pid, row.name, info)
		}
		if checked++; checked == 5 {
			break
		}
	}
	if checked == 0 {
		t.Skip("no process refused this user a handle, so there is nothing to check")
	}
	t.Logf("%d refused processes checked", checked)
}

// BenchmarkProcessTableRead is the cost of one detection pass's table read,
// which the pull request states: one NtQuerySystemInformation into a reused
// buffer, and building the tree.
func BenchmarkProcessTableRead(b *testing.B) {
	var (
		buf   []byte
		table procTable
		ok    bool
	)
	for b.Loop() {
		buf, table, ok = readProcTable(buf)
		if !ok {
			b.Fatal("the process table could not be read")
		}
	}
	b.ReportMetric(float64(len(table.procs)), "procs")
}

// freshTable makes the next currentProcTable read the table again.
func freshTable(t *testing.T) {
	t.Helper()
	processTable.Lock()
	processTable.ok = false
	processTable.Unlock()
}

// openConsolePane opens a pane on a pseudo console running argv, as the
// daemon opens one, and returns its root pid. The pane and every process
// under it are killed when the test ends.
func openConsolePane(t *testing.T, argv ...string) int {
	t.Helper()
	pty, cmd, err := ptyspawn.Spawn(80, 24, func() *exec.Cmd { return exec.Command(argv[0], argv[1:]...) }, nil)
	if err != nil {
		t.Fatalf("Spawn %q: %v", argv, err)
	}
	root := cmd.Process.Pid
	// The pane blocks once its output is not read. It is read, and a host
	// that asks for the terminal's attributes answered as tuios's emulator
	// would, through copies of the pipe handles that the reader closes
	// itself: closing the pane closes its own handles, and closing a handle
	// a read still waits on is an invalid handle under strict handle checks.
	pipes, ok := pty.(interface {
		InPipeWriteFd() uintptr
		OutPipeReadFd() uintptr
	})
	if !ok {
		t.Fatalf("the pane is on %T, not the inbox ConPTY", pty)
	}
	in, out := dupHandle(t, pipes.InPipeWriteFd()), dupHandle(t, pipes.OutPipeReadFd())
	done := make(chan struct{})
	t.Cleanup(func() {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(root)).Run()
		_ = cmd.Process.Kill()
		_ = pty.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the pane's output did not close with the pane")
		}
	})
	go func() {
		defer close(done)
		defer func() { _ = windows.CloseHandle(in) }()
		defer func() { _ = windows.CloseHandle(out) }()
		buf := make([]byte, 4096)
		for {
			var n uint32
			err := windows.ReadFile(out, buf, &n, nil)
			if bytes.Contains(buf[:n], []byte("\x1b[c")) {
				var wrote uint32
				_ = windows.WriteFile(in, []byte("\x1b[?62;4;22c"), &wrote, nil)
			}
			if err != nil {
				return
			}
		}
	}()
	return root
}

// dupHandle is a copy of handle h of this process, for a goroutine to use and
// close on its own.
func dupHandle(t *testing.T, h uintptr) windows.Handle {
	t.Helper()
	self := windows.CurrentProcess()
	var dup windows.Handle
	if err := windows.DuplicateHandle(self, windows.Handle(h), self, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		t.Fatalf("copy a pipe handle: %v", err)
	}
	return dup
}

// startChildOf starts a ping as a child of parent, with the creation flags
// given. It is killed when the test ends.
func startChildOf(t *testing.T, parent int, flags uint32) *exec.Cmd {
	t.Helper()
	h, err := windows.OpenProcess(windows.PROCESS_CREATE_PROCESS|windows.PROCESS_DUP_HANDLE, false, uint32(parent))
	if err != nil {
		t.Fatalf("open %d: %v", parent, err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(h) })
	cmd := exec.Command("ping", "-n", "60", "127.0.0.1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		ParentProcess: syscall.Handle(h),
		CreationFlags: flags,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start a child of %d: %v", parent, err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return cmd
}

// waitLeader waits until the leader of the pane whose root is root is a
// process named name, and returns it.
func waitLeader(t *testing.T, root int, name string) int {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	got, ok := 0, false
	for time.Now().Before(deadline) {
		freshTable(t)
		if got, ok = readForegroundPGID(root); ok && agentBaseName(readProcessInfo(got).comm) == name {
			return got
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the leader of %d never became %s: last read %d (%q), %v", root, name, got, readProcessInfo(got).comm, ok)
	return 0
}

// waitLeaderIs waits until pid leads the pane whose root is root.
func waitLeaderIs(t *testing.T, root, pid int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	got, ok := 0, false
	for time.Now().Before(deadline) {
		freshTable(t)
		if got, ok = readForegroundPGID(root); ok && got == pid {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("with a child on the root's console (%d), the leader = %d, %v; want that child", pid, got, ok)
}

// waitPidFreed waits until the process table listed under pid is gone: no
// process has the pid, or another process has taken it.
func waitPidFreed(t *testing.T, table procTable, pid int) {
	t.Helper()
	gone := func() bool {
		h, err := openProcess(pid)
		if err != nil {
			return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
		}
		defer func() { _ = windows.CloseHandle(h) }()
		created, _, ok := processTimes(h)
		return ok && created != table.procs[pid].created
	}
	deadline := time.Now().Add(15 * time.Second)
	for !gone() {
		if time.Now().After(deadline) {
			t.Fatalf("the process %d is still there after it was waited on", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitSameConsole waits until pid is attached to the console root is. A
// process attaches as it starts, after CreateProcess returns, and until then
// reads the pid of the process that created it as its host. This process
// creates both here, so the host they share must be a console host.
func waitSameConsole(t *testing.T, root, pid int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		freshTable(t)
		table, ok := currentProcTable()
		if ok {
			r, p := probeProcess(table, root), probeProcess(table, pid)
			if attached(table, r) && p.consoleKnown && p.alive && r.console == p.console {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the child %d never joined the console of %d", pid, root)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitDetached waits until root is attached to its console and pid, started
// with no console, reads none. Until they attach, both read this process,
// which created them, as their host, and the child reads as on the root's
// console.
func waitDetached(t *testing.T, root, pid int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		freshTable(t)
		table, ok := currentProcTable()
		var r, p procProbe
		if ok {
			r, p = probeProcess(table, root), probeProcess(table, pid)
			if attached(table, r) && p.alive && p.consoleKnown && p.console == 0 {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the root %d never attached with its detached child %d on no console: last read %+v and %+v", root, pid, r, p)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// attached is whether p reads a console host: a conhost.exe or
// OpenConsole.exe the table lists, and not this process, whose pid a process
// it started reads until it attaches.
func attached(table procTable, p procProbe) bool {
	if !p.consoleKnown || p.console == 0 || p.console == os.Getpid() {
		return false
	}
	name := strings.ToLower(table.procs[p.console].name)
	return name == "conhost.exe" || name == "openconsole.exe"
}
