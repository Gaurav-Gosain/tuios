//go:build !windows && !js

package session

import "syscall"

func hangUpWarm(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGHUP)
	_ = syscall.Kill(pid, syscall.SIGHUP)
}

func signalTake(pid int, kind string) {
	sig := syscall.SIGUSR2
	if kind == "bash" {
		sig = syscall.SIGWINCH
	}
	_ = syscall.Kill(pid, sig)
}
