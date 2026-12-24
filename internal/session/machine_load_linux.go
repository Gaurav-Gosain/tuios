package session

import (
	"os"
	"strconv"
	"strings"
)

func readMachineLoad() (load1, memPct float64, ok bool) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, false
	}
	f, _, _ := strings.Cut(string(b), " ")
	load1, err = strconv.ParseFloat(f, 64)
	if err != nil {
		return 0, 0, false
	}
	if m, ok := readMemory(); ok {
		memPct = 100 * float64(m.total-m.available) / float64(m.total)
	}
	return load1, memPct, true
}
