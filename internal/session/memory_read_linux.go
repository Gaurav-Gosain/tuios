package session

import (
	"bytes"
	"os"
	"strconv"
)

func containerMemory() int64 {
	b, _ := os.ReadFile("/sys/fs/cgroup/memory.max")
	n, _ := strconv.ParseInt(string(bytes.TrimSpace(b)), 10, 64)
	return n
}

func readOOMKills() (uint64, bool) {
	b, err := os.ReadFile("/proc/vmstat")
	if err != nil {
		return 0, false
	}
	_, rest, ok := bytes.Cut(b, []byte("\noom_kill "))
	if !ok {
		return 0, false
	}
	n, _, _ := bytes.Cut(rest, []byte("\n"))
	v, err := strconv.ParseUint(string(n), 10, 64)
	return v, err == nil
}
