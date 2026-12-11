//go:build !unix

package session

import (
	"os/exec"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

func procGroupOf(int) (pgid, sid int, ok bool) { return 0, 0, false }

func execOwnSession(cmd *exec.Cmd) { childproc.OwnGroup(cmd) }

func killSession(int) {}
