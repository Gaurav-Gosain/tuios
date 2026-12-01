//go:build !unix || js

package session

import "os"

func killPaneTree(proc *os.Process, _ <-chan struct{}) {
	if proc != nil {
		_ = proc.Kill()
	}
}

func waitPaneGraces() {}
