package session

import (
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const memoryLowBytes = 2 << 30

type memoryRead struct {
	available, total int64
}

// MachineMemory is the memory of this machine, or of the container that tuios
// runs in when that is less. It is zero when tuios cannot read it.
func MachineMemory() int64 {
	m, _ := readMemory()
	if limit := containerMemory(); limit > 0 && (m.total == 0 || limit < m.total) {
		return limit
	}
	return m.total
}

func (m memoryRead) low() bool {
	return m.total > 0 && m.available < min(memoryLowBytes, m.total/10)
}

func (m memoryRead) words() string {
	return "Memory is low: " + units.Bytes(m.available) + " of " + units.Bytes(m.total) + " is free."
}

func readMemory() (memoryRead, bool) {
	path := os.Getenv("TUIOS_MEMINFO")
	if path == "" {
		if runtime.GOOS != "linux" {
			return memoryRead{}, false
		}
		path = "/proc/meminfo"
	}
	b, err := os.ReadFile(path)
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
