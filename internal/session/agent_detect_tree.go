package session

import (
	"cmp"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type tableProc struct {
	pid, ppid int
	created   int64
	name      string
}

type procTable struct {
	procs    map[int]tableProc
	children map[int][]int
}

func newProcTable(rows []tableProc) procTable {
	t := procTable{procs: make(map[int]tableProc, len(rows)), children: map[int][]int{}}
	for _, r := range rows {
		if r.pid <= 0 || r.ppid == r.pid {
			continue
		}
		t.procs[r.pid] = r
	}
	for _, r := range t.procs {
		if parent, ok := t.procs[r.ppid]; ok && r.created >= parent.created {
			t.children[r.ppid] = append(t.children[r.ppid], r.pid)
		}
	}
	for ppid, kids := range t.children {
		sortx.SortFunc(kids, func(a, b int) int {
			if c := cmp.Compare(t.procs[b].created, t.procs[a].created); c != 0 {
				return c
			}
			return cmp.Compare(b, a)
		})
		t.children[ppid] = kids
	}
	return t
}

type procProbe struct {
	readable     bool
	alive        bool
	console      int
	consoleKnown bool
}

func consoleLeader(t procTable, root int, probe func(pid int) procProbe) (int, bool) {
	r, ok := t.procs[root]
	if !ok {
		return 0, false
	}
	if !loginShells[agentBaseName(r.name)] {
		return root, true
	}
	host := probe(root)
	if host.readable && !host.alive {
		return 0, false
	}
	seen := map[int]bool{root: true}
	leader := root
	for {
		next, readable := t.consoleChild(leader, host, probe, seen)
		if next == 0 {
			return leader, true
		}
		leader = next
		seen[next] = true
		if !readable || !loginShells[agentBaseName(t.procs[next].name)] {
			return leader, true
		}
	}
}

func (t procTable) consoleChild(pid int, root procProbe, probe func(int) procProbe, seen map[int]bool) (int, bool) {
	for _, child := range t.children[pid] {
		if seen[child] {
			continue
		}
		p := probe(child)
		if !p.readable {
			return child, false
		}
		if !p.alive {
			continue
		}
		if root.consoleKnown && p.consoleKnown && p.console != root.console {
			continue
		}
		return child, true
	}
	return 0, true
}

func (t procTable) walk(leader, limit, depth int, read func(int) foregroundInfo) func(yield func(foregroundInfo) bool) {
	return func(yield func(foregroundInfo) bool) {
		seen := map[int]bool{leader: true}
		n := 0
		var down func(pid, d int) bool
		down = func(pid, d int) bool {
			if d > depth {
				return true
			}
			for _, child := range t.children[pid] {
				if seen[child] {
					continue
				}
				seen[child] = true
				if n >= limit {
					return false
				}
				info := read(child)
				if info.comm == "" && len(info.argv) == 0 {
					continue
				}
				n++
				info.pid = child
				info.depth = d
				if !yield(info) || !down(child, d+1) {
					return false
				}
			}
			return true
		}
		down(leader, 1)
	}
}
