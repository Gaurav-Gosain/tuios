//go:build unix && !linux

package procprio

import (
	"os/exec"

	"golang.org/x/sys/unix"
)

func startWith(cmd *exec.Cmd, start func() error) error {
	if err := start(); err != nil {
		return err
	}
	if cmd.Process == nil {
		return nil
	}
	want := Normal()
	if nice, err := unix.Getpriority(unix.PRIO_PROCESS, 0); err == nil && nice < want {
		_ = unix.Setpriority(unix.PRIO_PROCESS, cmd.Process.Pid, want)
	}
	return nil
}
