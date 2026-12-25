package tuie2e

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const survivorGrace = 5 * time.Second

func failSurvivors(t *testing.T, base string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return
	}
	v, loaded := survivorRoots.LoadOrStore(t, &rootList{})
	roots := v.(*rootList)
	roots.add(base)
	if loaded {
		return
	}
	limitTest(t, roots.all)
	t.Cleanup(func() {
		defer survivorRoots.Delete(t)
		bases := roots.all()
		deadline := time.Now().Add(survivorGrace)
		left := testProcs(bases)
		pace := newPollPace(pollMax)
		for len(left) > 0 && time.Now().Before(deadline) {
			pace.waitUntil(deadline)
			left = testProcs(bases)
		}
		for _, pid := range left {
			t.Errorf("ASSERTION: a process this test started still runs %s after its teardown, so it is killed now: %s", survivorGrace, describeProc(pid))
			if p, err := os.FindProcess(pid); err == nil && ownedBy(pid, bases) {
				_ = p.Kill()
			}
		}
	})
}

var survivorRoots sync.Map

type rootList struct {
	mu    sync.Mutex
	bases []string
}

func (r *rootList) add(base string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.bases, base) {
		r.bases = append(r.bases, base)
	}
}

func (r *rootList) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.bases)
}

func testProcs(bases []string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		if ownedBy(pid, bases) {
			out = append(out, pid)
		}
	}
	return out
}

func ownedBy(pid int, bases []string) bool {
	dir := filepath.Join("/proc", strconv.Itoa(pid))
	if cwd, err := os.Readlink(filepath.Join(dir, "cwd")); err == nil && underAny(cwd, bases) {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(dir, "environ"))
	if err != nil {
		return false
	}
	for kv := range bytes.SplitSeq(raw, []byte{0}) {
		k, v, ok := strings.Cut(string(kv), "=")
		if ok && (k == "HOME" || strings.HasPrefix(k, "XDG_")) && underAny(v, bases) {
			return true
		}
	}
	return false
}

func underAny(path string, bases []string) bool {
	return slices.ContainsFunc(bases, func(base string) bool { return under(path, base) })
}

func under(path, base string) bool {
	path = strings.TrimSuffix(path, " (deleted)")
	return path == base || strings.HasPrefix(path, base+string(filepath.Separator))
}
