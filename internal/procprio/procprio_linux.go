//go:build linux

package procprio

import (
	"os/exec"
	"runtime"

	"golang.org/x/sys/unix"
)

const (
	ioprioWhoProcess = 1
	ioprioClassShift = 13
	ioprioClassRT    = 1
	ioprioClassBE    = 2
	ioprioNormalBE   = 4
)

func startWith(cmd *exec.Cmd, start func() error) error {
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.Pdeathsig != 0 {
		return startThenReset(cmd, start)
	}
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if unix.Gettid() == unix.Getpid() {
			errc <- startThenReset(cmd, start)
			runtime.UnlockOSThread()
			return
		}
		changed := resetThread()
		errc <- start()
		if !changed {
			runtime.UnlockOSThread()
		}
	}()
	return <-errc
}

func niceOf(tid int) (int, bool) {
	raw, err := unix.Getpriority(unix.PRIO_PROCESS, tid)
	if err != nil {
		return 0, false
	}
	return 20 - raw, true
}

func ioprioOf(tid int) (int, bool) {
	r, _, errno := unix.Syscall(unix.SYS_IOPRIO_GET, ioprioWhoProcess, uintptr(tid), 0)
	if errno != 0 {
		return 0, false
	}
	return int(r), true
}

func raisedIO(prio int) bool {
	class, level := prio>>ioprioClassShift, prio&0xff
	return class == ioprioClassRT || (class == ioprioClassBE && level < ioprioNormalBE)
}

func setIoprioNone(tid int) bool {
	_, _, errno := unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProcess, uintptr(tid), 0)
	return errno == 0
}

func resetThread() bool {
	changed := false
	want := Normal()
	if nice, ok := niceOf(0); ok && nice < want {
		changed = unix.Setpriority(unix.PRIO_PROCESS, 0, want) == nil
	}
	if prio, ok := ioprioOf(0); ok && raisedIO(prio) {
		changed = setIoprioNone(0) || changed
	}
	return changed
}

func startThenReset(cmd *exec.Cmd, start func() error) error {
	if err := start(); err != nil {
		return err
	}
	if cmd.Process != nil {
		resetChild(cmd.Process.Pid)
	}
	return nil
}

func resetChild(pid int) {
	want := Normal()
	if nice, ok := niceOf(0); ok && nice < want {
		_ = unix.Setpriority(unix.PRIO_PROCESS, pid, want)
	}
	if prio, ok := ioprioOf(0); ok && raisedIO(prio) {
		_ = setIoprioNone(pid)
	}
}
