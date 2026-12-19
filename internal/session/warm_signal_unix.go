//go:build !windows && !js

package session

import "syscall"

func hangUpWarm(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGHUP)
	_ = syscall.Kill(pid, syscall.SIGHUP)
}

func signalWinch(pid int) {
	_ = syscall.Kill(pid, syscall.SIGWINCH)
}
