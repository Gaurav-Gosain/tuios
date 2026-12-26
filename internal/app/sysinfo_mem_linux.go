//go:build linux

package app

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
)

func readRAMPercent() (float64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	return parseMemInfoPercent(f)
}

func parseMemInfoPercent(r io.Reader) (float64, bool) {
	var total, avail, free, buffers, cached, sreclaim uint64
	var hasAvail bool
	s := bufio.NewScanner(r)
	for s.Scan() {
		line := s.Text()
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		var dst *uint64
		switch key {
		case "MemTotal":
			dst = &total
		case "MemAvailable":
			dst = &avail
			hasAvail = true
		case "MemFree":
			dst = &free
		case "Buffers":
			dst = &buffers
		case "Cached":
			dst = &cached
		case "SReclaimable":
			dst = &sreclaim
		default:
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			*dst = v
		}
	}
	if s.Err() != nil || total == 0 {
		return 0, false
	}
	if !hasAvail {
		avail = free + buffers + cached + sreclaim
	}
	if avail >= total {
		return 0, true
	}
	return float64(total-avail) / float64(total) * 100, true
}
