//go:build unix

package session

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestOnlyTheHolderOfTheLockIsTheDaemon: kill-server signals the process that
// LiveDaemonPID gives. The pid file, and the record of the holder with another
// start time, name a process that is not the daemon, and neither counts. The
// process that holds the lock and recorded itself is found.
func TestOnlyTheHolderOfTheLockIsTheDaemon(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "tuios.sock")
	sleep := exec.Command("sleep", "30")
	if err := sleep.Start(); err != nil {
		t.Skip("no sleep: ", err)
	}
	t.Cleanup(func() { _ = sleep.Process.Kill(); _ = sleep.Wait() })
	other := strconv.Itoa(sleep.Process.Pid)
	put := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(sock+".pid", other)
	lock, err := acquireStartLock(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	if pid := LiveDaemonPID(sock); pid != 0 {
		t.Errorf("with only a pid file, LiveDaemonPID gives %d, a sleep that is not a daemon", pid)
	}
	put(startOwnerPath(sock), other+" 1")
	if pid := LiveDaemonPID(sock); pid != 0 {
		t.Errorf("with another start time, LiveDaemonPID gives %d, a sleep that is not a daemon", pid)
	}
	if !DaemonLockHeld(sock) {
		t.Error("the lock is held, and DaemonLockHeld says no")
	}
	(&Daemon{}).writeStartOwner(sock)
	if pid := LiveDaemonPID(sock); pid != os.Getpid() {
		t.Errorf("LiveDaemonPID gives %d, want %d, which holds the lock", pid, os.Getpid())
	}
}

// TestALookAtTheLockDoesNotStopADaemonThatStarts: a command that looks at the
// start lock holds it for a moment. A daemon that starts at that moment waits
// and gets the lock. A lock that another daemon keeps still refuses it.
func TestALookAtTheLockDoesNotStopADaemonThatStarts(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "tuios.sock")
	look, err := acquireStartLock(sock)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(startLockWait/4, func() { _ = look.Close() })
	lock, err := acquireStartLock(sock)
	if err != nil {
		t.Fatalf("a look at the lock stopped a daemon that starts: %v", err)
	}
	defer func() { _ = lock.Close() }()
	if second, err := acquireStartLock(sock); err == nil {
		_ = second.Close()
		t.Error("two daemons hold the start lock")
	}
}

// TestAStartGivesUpBesideADaemonThatAnswers: a daemon that starts while another
// one answers does not wait for the lock. If it did, it would take over when
// that daemon stops, and a daemon would run after kill-server.
func TestAStartGivesUpBesideADaemonThatAnswers(t *testing.T) {
	sock := filepath.Join(testutil.RuntimeDir(t), "t.sock")
	running, err := acquireStartLock(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = running.Close() }()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	result := make(chan error, 1)
	go func() {
		late, err := acquireStartLock(sock)
		if late != nil {
			_ = late.Close()
		}
		result <- err
	}()
	if err := l.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := l.Accept()
	if err != nil {
		t.Fatalf("the second daemon did not probe the listener: %v", err)
	}
	_ = conn.Close()
	unlockFile(running)
	if err := <-result; !errors.Is(err, ErrDaemonStarting) {
		t.Fatalf("the second daemon returned %v after the probe, want %v", err, ErrDaemonStarting)
	}
}

// TestADaemonThatEndsFreesTheLockForTheNextOne: after a live upgrade the
// keeper holds a copy of the lock for a moment. A daemon that ends in that
// moment frees the lock all the same, so the next daemon starts.
func TestADaemonThatEndsFreesTheLockForTheNextOne(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "tuios.sock")
	lock, err := acquireStartLock(sock)
	if err != nil {
		t.Fatal(err)
	}
	keeper, err := syscall.Dup(int(lock.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(keeper) })
	(&Daemon{startLock: lock}).releaseStartLock()
	next, err := acquireStartLock(sock)
	if err != nil {
		t.Fatalf("the next daemon cannot start: %v", err)
	}
	_ = next.Close()
}
