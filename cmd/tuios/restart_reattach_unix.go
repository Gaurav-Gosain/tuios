//go:build !windows

package main

import (
	"fmt"
	"syscall"
)

func execClient(bin string, args []string, env ...string) error {
	stopCPUProfile()
	if err := syscall.Exec(bin, append([]string{bin}, args...), append(clientExecEnv(), env...)); err != nil {
		return &diagnosticError{
			What: fmt.Sprintf("tuios could not start %s on this terminal: %v.", bin, err),
			Fix:  "Start tuios again. Your session is on the daemon.",
			Err:  err,
		}
	}
	return nil
}
