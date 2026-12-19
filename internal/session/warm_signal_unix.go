//go:build !windows && !js

package session

import "syscall"

func hangUpWarm(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGHUP)
	_ = syscall.Kill(pid, syscall.SIGHUP)
}

func signalTake(pid int, kind string) {
	if kind == "bash" {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGUSR2)
}
