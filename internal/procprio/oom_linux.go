//go:build linux

package procprio

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"golang.org/x/sys/unix"
)

const (
	oomMax    = 1000
	oomMargin = 200
	oomPasses = 16
)

var childOOM atomic.Int32

type oomLog struct {
	mu   sync.Mutex
	logf func(string, ...any)
	told map[string]bool
}

var oom oomLog

var (
	writeOOMScore = func(proc *os.Root, score int) error {
		return proc.WriteFile("oom_score_adj", []byte(strconv.Itoa(score)), 0)
	}
	oomUnit    = panescope.Unit
	oomScopes  = panescope.Scopes
	cgroupRoot = "/sys/fs/cgroup"
)

func protect(logf func(string, ...any)) (own, child int, ok bool) {
	self, err := os.OpenRoot("/proc/self")
	if err == nil {
		defer func() { _ = self.Close() }()
		own, err = readOOMScore(self)
	}
	if err != nil {
		if logf != nil {
			logf("OOM score: the daemon cannot read its own, so it changes none: %v", err)
		}
		return 0, 0, false
	}
	for low := 0; low < own; {
		mid := low + (own-low-1)/2
		if writeOOMScore(self, mid) == nil {
			own = mid
		} else {
			low = mid + 1
		}
	}
	child = min(max(own, 0)+oomMargin, oomMax)
	oom.mu.Lock()
	oom.logf = logf
	oom.mu.Unlock()
	childOOM.Store(int32(child)) //nolint:gosec // at most 1000
	return own, child, true
}

type oomRaise struct {
	want    int
	self    int
	leaders map[int]bool
	ups     map[int]bool
	unit    string
	scopes  []string
	seen    map[int]bool
	others  map[int]bool
	again   bool
}

type oomQueue struct {
	mu   sync.Mutex
	pids []int
	runs bool
}

var oomNext oomQueue

func raiseSoon(pid int) {
	want := int(childOOM.Load())
	if want == 0 {
		return
	}
	if proc, err := os.OpenRoot("/proc/" + strconv.Itoa(pid)); err == nil {
		raiseOne(proc, pid, want)
		_ = proc.Close()
	}
	q := &oomNext
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pids = append(q.pids, pid)
	if !q.runs {
		q.runs = true
		go q.run()
	}
}

func (q *oomQueue) run() {
	for {
		q.mu.Lock()
		pids := q.pids
		q.pids = nil
		q.runs = len(pids) > 0
		q.mu.Unlock()
		if len(pids) == 0 {
			return
		}
		raise(pids)
	}
}

func raiseOne(proc *os.Root, pid, want int) (wrote, ended bool) {
	score, err := readOOMScore(proc)
	if err == nil && score < want {
		err = writeOOMScore(proc, want)
		wrote = err == nil
	}
	if ended = gone(err); err != nil && !ended {
		oom.tell("OOM score: the system refused the value for process %d. The kernel can take the daemon before a pane. Later refusals are not logged: %v", pid, err)
	}
	return wrote, ended
}

func raise(pids []int) {
	r := oomRaise{want: int(childOOM.Load()), self: os.Getpid(), leaders: map[int]bool{}, others: map[int]bool{}}
	if r.want == 0 || len(pids) == 0 {
		return
	}
	for _, pid := range pids {
		r.leaders[pid] = true
	}
	r.unit, r.scopes = oomUnit(), oomScopes(pids...)
	for range oomPasses {
		r.look(pids)
		if !r.again {
			return
		}
	}
}

func (r *oomRaise) look(pids []int) {
	r.again, r.seen, r.ups = false, map[int]bool{r.self: true}, map[int]bool{}
	for _, pid := range pids {
		r.tree(pid, r.self, false)
	}
	for _, scope := range r.scopes {
		for _, pid := range membersOf(scope) {
			r.tree(pid, 0, false)
		}
	}
	for up := r.self; up > 0; {
		proc, err := os.OpenRoot("/proc/" + strconv.Itoa(up))
		if err != nil {
			oom.tell(unreadable, up, err)
			break
		}
		for _, pid := range childrenOf(proc, up) {
			if r.mine(pid) {
				r.tree(pid, 0, false)
			}
		}
		if up != r.self {
			r.ups[up] = true
		}
		up = statOf(proc).parent
		_ = proc.Close()
	}
	if r.unit != "" {
		for _, pid := range membersOf(r.unit) {
			r.tree(pid, 0, true)
		}
	}
}

func (r *oomRaise) mine(pid int) bool {
	if r.others[pid] {
		return false
	}
	sid, err := unix.Getsid(pid)
	group, _ := unix.Getpgid(pid)
	r.again = r.again || err != nil
	ours := r.leaders[sid] || r.leaders[group]
	r.others[pid] = err == nil && !ours
	return ours
}

func (r *oomRaise) tree(pid, parent int, orphan bool) {
	if pid <= 1 || r.seen[pid] {
		return
	}
	proc, err := os.OpenRoot("/proc/" + strconv.Itoa(pid))
	if err != nil {
		r.again = r.again || !r.leaders[pid]
		return
	}
	defer func() { _ = proc.Close() }()
	if orphan && isTuios(proc) || !r.owns(proc, parent, orphan) {
		return
	}
	r.seen[pid] = true
	wrote, ended := raiseOne(proc, pid, r.want)
	r.again = r.again || wrote || ended && !r.leaders[pid]
	for _, child := range childrenOf(proc, pid) {
		r.tree(child, pid, orphan)
	}
}

func (r *oomRaise) owns(proc *os.Root, parent int, orphan bool) bool {
	st := statOf(proc)
	switch {
	case parent > 0 && st.parent == parent, r.leaders[st.session], r.leaders[st.group]:
		return true
	case orphan && !r.ups[st.parent]:
		return false
	}
	raw, _ := proc.ReadFile("cgroup")
	path, _ := strings.CutPrefix(string(bytes.TrimSpace(raw)), "0::")
	return orphan && path == r.unit || slices.Contains(r.scopes, path)
}

func isTuios(proc *os.Root) bool {
	exe, _ := proc.Readlink("exe")
	return strings.HasPrefix(filepath.Base(exe), "tuios")
}

func membersOf(group string) []int {
	raw, _ := os.ReadFile(cgroupRoot + group + "/cgroup.procs")
	return numbers(raw)
}

const unreadable = "OOM score: tuios cannot read the children of process %d, so it can miss a program there. Later cases are not logged: %v"

func (o *oomLog) tell(format string, pid int, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.told[format] || o.logf == nil {
		return
	}
	if o.told == nil {
		o.told = map[string]bool{}
	}
	o.told[format] = true
	o.logf(format, pid, err)
}

func gone(err error) bool { return errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) }

type procStat struct{ parent, group, session int }

func statOf(proc *os.Root) procStat {
	raw, _ := proc.ReadFile("stat")
	f := strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
	if len(f) < 4 {
		return procStat{}
	}
	parent, _ := strconv.Atoi(f[1])
	group, _ := strconv.Atoi(f[2])
	session, _ := strconv.Atoi(f[3])
	return procStat{parent, group, session}
}

func childrenOf(proc *os.Root, pid int) []int {
	dir, err := proc.Open("task")
	var tasks []string
	if err == nil {
		tasks, err = dir.Readdirnames(-1)
		_ = dir.Close()
	}
	var out []int
	for _, task := range tasks {
		raw, readErr := proc.ReadFile("task/" + task + "/children")
		out = append(out, numbers(raw)...)
		if readErr != nil && !gone(readErr) {
			err = readErr
		}
	}
	if err != nil && !gone(err) {
		oom.tell(unreadable, pid, err)
	}
	return out
}

func numbers(raw []byte) []int {
	var out []int
	for _, f := range strings.Fields(string(raw)) {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func readOOMScore(proc *os.Root) (int, error) {
	raw, err := proc.ReadFile("oom_score_adj")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(bytes.TrimSpace(raw)))
}
