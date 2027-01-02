//go:build linux

package session

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

const usageSupported = true

func procUsage(roots map[int]paneProc) (map[int]paneProc, map[int]*procStat) {
	owner := paneTrees(roots)
	stats := make(map[int]*procStat, len(owner))
	readProcStats(owner, stats)
	return owner, stats
}

func readProcStats(owner map[int]paneProc, stats map[int]*procStat) {
	page := int64(os.Getpagesize())
	for pid := range owner {
		b, err := procinfo.File(pid, "stat")
		if err != nil {
			continue
		}
		s := string(b)
		f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		if len(f) < 22 {
			continue
		}
		ut, _ := strconv.ParseInt(f[11], 10, 64)
		st, _ := strconv.ParseInt(f[12], 10, 64)
		rss, _ := strconv.ParseInt(f[21], 10, 64)
		stats[pid] = &procStat{cpu: time.Duration(ut+st) * 10 * time.Millisecond, rss: rss * page}
	}
}

func crewProcUsage(roots map[int]paneProc) (map[int]paneProc, map[int]*procStat) {
	owner := paneTrees(roots)
	scopes := make(map[paneProc]string)
	stats := make(map[int]*procStat, len(owner))
	for pid, pane := range roots {
		if paths := panescope.Scopes(pid); len(paths) == 1 {
			if st := scopeUsage("/sys/fs/cgroup" + paths[0]); st != nil {
				scopes[pane] = paths[0]
				stats[-pid] = st
				delete(owner, pid)
			}
		}
	}
	for pid, pane := range owner {
		if scope := scopes[pane]; scope != "" {
			group, err := procinfo.File(pid, "cgroup")
			if err != nil || inCrewScope(string(group), scope) {
				delete(owner, pid)
			}
		}
	}
	readProcStats(owner, stats)
	for pid, pane := range roots {
		if stats[-pid] != nil {
			owner[-pid] = pane
		}
	}
	return owner, stats
}

func inCrewScope(group, scope string) bool {
	for line := range strings.Lines(group) {
		if path, ok := strings.CutPrefix(line, "0::"); ok {
			path = strings.TrimSpace(path)
			return path == scope || strings.HasPrefix(path, scope+"/")
		}
	}
	return false
}

func scopeUsage(dir string) *procStat {
	mem, err := os.ReadFile(dir + "/memory.current")
	if err != nil {
		return nil
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(mem)), 10, 64)
	if err != nil {
		return nil
	}
	cpu, _ := os.ReadFile(dir + "/cpu.stat")
	for line := range strings.Lines(string(cpu)) {
		if raw, ok := strings.CutPrefix(line, "usage_usec "); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
				return &procStat{rss: size, cpu: time.Duration(n) * time.Microsecond}
			}
		}
	}
	return nil
}
