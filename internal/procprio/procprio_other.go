//go:build !unix

package procprio

import "os/exec"

func startWith(_ *exec.Cmd, start func() error) error { return start() }
