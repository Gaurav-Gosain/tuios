//go:build unix

package session

import (
	"os/exec"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"golang.org/x/sys/unix"
)

func procGroupOf(pid int) (pgid, sid int, ok bool) {
	pgid, err := unix.Getpgid(pid)
	if err != nil || pgid <= 0 {
		return 0, 0, false
	}
	sid, err = unix.Getsid(pid)
	if err != nil || sid <= 0 {
		return 0, 0, false
	}
	return pgid, sid, true
}

func execOwnSession(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	cmd.Cancel = func() error {
		killSession(cmd.Process.Pid)
		return nil
	}
}

func killSession(sid int) {
	if sid <= 0 {
		return
	}
	_ = unix.Kill(-sid, unix.SIGKILL)
	for _, pid := range procinfo.SessionMembers(sid) {
		_ = unix.Kill(pid, unix.SIGKILL)
	}
}
