package session

import (
	"io"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"
)

type discardedPTY struct{ xpty.Pty }

func (discardedPTY) Close() error { return nil }

func TestWarmDiscardReapsShellThatIgnoresHangup(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap '' HUP; printf r; read -r line`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var ready [1]byte
	if _, err := io.ReadFull(output, ready[:]); err != nil {
		_ = input.Close()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	ws := &warmShell{pty: discardedPTY{}, cmd: cmd, envFile: filepath.Join(t.TempDir(), "warm"), done: make(chan struct{})}
	close(ws.done)
	ws.discard()
	eventually(t, "the end of the discarded shell", 3*time.Second, func() bool {
		return cmd.Process.Signal(syscall.Signal(0)) != nil
	})
}
