//go:build !windows && !js

package handover

import (
	"os"
	"strconv"
	"syscall"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Pass writes st where the process this one becomes can read it, and returns
// the variable to start that process with. The file has no name on the disk.
func Pass(st *State) (env string, err error) {
	data, err := jsonx.Marshal(st)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "tuios-handover-")
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if err := os.Remove(f.Name()); err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		return "", err
	}
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		return "", err
	}
	return Env + "=" + strconv.Itoa(fd), nil
}
