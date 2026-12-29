package session

import (
	"os/exec"
	"testing"
	"time"

	"tuios.dev/vt"
)

func TestWarmPoolClosesDuringStart(t *testing.T) {
	if !warmSupported {
		t.Skip("This system does not support warm shells.")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("This test needs Bash.")
	}
	home := t.TempDir()
	t.Setenv("XDG_STATE_HOME", home)
	p := newWarmPool()
	p.setDir(home)
	p.setSize(1)
	p.recent = []string{"one"}
	cmd := warmTestCmd(home, "HOME="+home)
	cmd.Path = bash
	cmd.Args = append(cmd.Args, "-c", "exit 0")
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.fill("one", warmTemplate{
			cmd: cmd, kind: "bash", answer: true, w: 80, h: 24,
			setUp: func(vt.Terminal) {
				p.Close()
				close(started)
			},
		})
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("The shell did not start in time.")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("The pool waits for a reader that it never started.")
	}
}
