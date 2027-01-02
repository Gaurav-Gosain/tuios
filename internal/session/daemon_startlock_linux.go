package session

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const fdBatch = 32

func holdsFileLock(pid int, path string) bool {
	want, err := os.Stat(path)
	if err != nil {
		return false
	}
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	dir, err := os.Open(filepath.Join(proc, "fd"))
	if err != nil {
		return false
	}
	defer func() { _ = dir.Close() }()
	for {
		names, err := dir.Readdirnames(fdBatch)
		for _, name := range names {
			got, err := os.Stat(filepath.Join(proc, "fd", name))
			if err != nil || !os.SameFile(want, got) {
				continue
			}
			info, err := os.ReadFile(filepath.Join(proc, "fdinfo", name))
			if err == nil && strings.Contains(string(info), "FLOCK") {
				return true
			}
		}
		if err != nil {
			return false
		}
	}
}
