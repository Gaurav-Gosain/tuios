//go:build linux || darwin

package procinfo

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestStartTimePinsAProcess(t *testing.T) {
	a, ok := StartTime(os.Getpid())
	if !ok {
		t.Fatal("the start time of this process cannot be read")
	}
	if b, _ := StartTime(os.Getpid()); a != b {
		t.Errorf("the start time changed: %d, then %d", a, b)
	}
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if _, ok := StartTime(cmd.Process.Pid); ok {
		t.Error("a process that exited has a start time")
	}
}

// TestAnEndedProcessHasNoLiveStart: a process that ended keeps its pid until its
// parent reads its exit, and it still counted as alive.
func TestAnEndedProcessHasNoLiveStart(t *testing.T) {
	cmd := exec.Command("true")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	_, _ = io.ReadAll(out)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, ok := LiveStart(cmd.Process.Pid); !ok {
			return
		}
		if time.Now().After(end) {
			t.Fatal("ASSERTION: a process that ended still counts as alive")
		}
	}
}

func TestPeerPIDIsTheDialer(t *testing.T) {
	sock := filepath.Join(testutil.RuntimeDir(t), "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := net.Dial("unix", sock)
		if err == nil {
			defer c.Close()
			var b [1]byte
			_, _ = c.Read(b[:])
		}
	}()
	conn, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if got := PeerPID(conn); got != os.Getpid() {
		t.Errorf("PeerPID = %d, want %d", got, os.Getpid())
	}
}
