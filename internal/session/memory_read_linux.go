package session

import (
	"bytes"
	"cmp"
	"os"
	"strconv"
	"strings"
)

func readMemory() (memoryRead, bool) {
	b, err := os.ReadFile(cmp.Or(os.Getenv("TUIOS_MEMINFO"), "/proc/meminfo"))
	if err != nil {
		return memoryRead{}, false
	}
	m := memoryRead{available: -1}
	for line := range strings.SplitSeq(string(b), "\n") {
		key, rest, _ := strings.Cut(line, ":")
		if key != "MemTotal" && key != "MemAvailable" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || v < 0 {
			continue
		}
		if key == "MemTotal" {
			m.total = v << 10
		} else {
			m.available = v << 10
		}
	}
	return m, m.total > 0 && m.available >= 0 && m.available <= m.total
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
