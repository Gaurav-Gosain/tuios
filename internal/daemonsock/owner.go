package daemonsock

import (
	"os"
	"strconv"
	"strings"
)

// StartOwner reads the PID and start time recorded by the daemon.
func StartOwner(socketPath string) (pid int, start uint64, ok bool) {
	data, err := os.ReadFile(socketPath + ".owner")
	if err != nil {
		return 0, 0, false
	}
	p, s, _ := strings.Cut(strings.TrimSpace(string(data)), " ")
	pid, err = strconv.Atoi(p)
	if err != nil || pid <= 1 {
		return 0, 0, false
	}
	start, err = strconv.ParseUint(s, 10, 64)
	return pid, start, err == nil
}
