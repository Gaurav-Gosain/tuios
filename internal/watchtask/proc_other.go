//go:build !unix

package watchtask

import (
	"os"
	"os/exec"
)

var stopSignals = []os.Signal{os.Interrupt}

func ownGroup(*exec.Cmd) {}

func signalGroup(cmd *exec.Cmd, _ os.Signal) { _ = cmd.Process.Kill() }

func killGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }

func shellArgv(line string) []string { return []string{"cmd", "/C", line} }
