package session

import (
	"cmp"
	"slices"
)

// The process tree behind the Windows half of the foreground resolver
// (agent_detect_windows.go). Windows has no process groups and no terminal
// that names its foreground, so the program a pane runs is picked from the
// parent pid tree by the rules in consoleLeader. The rules are kept here,
// with no build tag and over a table they are handed, so the Linux unit job
// runs their test: the Windows job runs only the tests it names.

// tableProc is one process as one snapshot of the process table listed it.
type tableProc struct {
	pid, ppid int
	// created is the creation time in the kernel's 100 ns ticks. Two
	// processes made within one clock tick (about 15.6 ms) share it.
	created int64
	// name is the image name, "pwsh.exe". The kernel gives it whoever owns
	// the process, so it is there when the process cannot be opened.
	name string
}

// procTable is one snapshot of every process, with each process's children
// newest first.
type procTable struct {
	procs    map[int]tableProc
	children map[int][]int
}

// newProcTable builds the tree from the rows of one snapshot.
//
// Pid 0 is the idle process and is no one's parent. A process that names
// itself as its parent is left out, or every walk through it would loop. A
// parent pid stays in the row after the parent exits, and Windows gives the
// pid to the next process that asks, so a process counts as a child only when
// it was created at or after its parent: a younger process holding the pid
// is not the parent. The comparison is >= because creation times share a
// clock tick.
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
		slices.SortFunc(kids, func(a, b int) int {
			if c := cmp.Compare(t.procs[b].created, t.procs[a].created); c != 0 {
				return c
			}
			return cmp.Compare(b, a)
		})
		t.children[ppid] = kids
	}
	return t
}

// procProbe is what the leader rules read of one process beyond the table.
type procProbe struct {
	// readable is false when the process could not be opened or whether it
	// runs could not be read. A pid with no process left is readable and not
	// alive.
	readable bool
	// alive is true while the process runs and is still the process the
	// table listed under its pid.
	alive bool
	// console is the pid of the console host the process is attached to, 0
	// for none. consoleKnown is false when the query failed. A process
	// attaches to its console as it starts, after CreateProcess returns, and
	// until then the query gives the pid of the process that created it, not
	// 0. A child the shell has just started reads the shell's pid for its
	// first tens of milliseconds, so it is passed over until it attaches: a
	// pass in that window reads the shell, and the next reads the program.
	console      int
	consoleKnown bool
}

// consoleLeader picks the process that holds the console of the pane whose
// root process is root: the Windows answer to the terminal's foreground
// process group, which readForegroundPGID returns. probe reads one process.
//
//  1. A root that is not a job-control shell is its own leader. A pane
//     started on a program has the program as its root, and its children are
//     its own helpers: an agent's MCP servers and tool shells are not what the
//     pane runs. Linux gives the same answer, since such a root does no job
//     control and the terminal's group stays its own.
//  2. Otherwise the leader is the newest live child on the root's console. A
//     child with another console host, or with none, is a window of its own, a
//     background job or a detached process, and does not read what is typed
//     into the pane. The host query is undocumented, so a child whose host
//     cannot be read stays a candidate. With no candidate the root holds the
//     console: a shell at its prompt.
//  3. A chosen child that is itself a shell is descended through the same
//     way, the way a nested interactive shell takes the terminal on Linux for
//     the jobs it runs. It also reaches the program behind cmd /c claude.cmd.
//  4. A newest candidate that cannot be read, a process another user or the
//     system owns, leads and is not descended into. Its comm still comes from
//     the table, so the pane reads as running that program, as darwin keeps a
//     process it may not read, and an agent claim counts misses before it
//     clears. Taking the root instead would call the pane idle while it runs
//     a program tuios may not open, and clear the claim at once.
//
// A root the table does not list, or a shell root that probes as exited, is
// no answer: (0, false). The pane's process is gone, and its children, which
// no longer share a console with it, are not its foreground. A shell root
// that cannot be read stays: its children are still filtered by what is
// known of their consoles. The shell test is loginShells alone. The seam is
// handed a pid and not the session, so a preferred_shell outside that list
// reads as rule 1: its own leader, as the bridge shells (wsl.exe, ssh.exe)
// are anyway.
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

// consoleChild is the newest live child of pid on the console root is
// attached to, 0 when there is none, and whether it could be read: a newest
// candidate that cannot be read is returned with false.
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

// walk yields the descendants of leader, depth first and newest first, at
// most limit no deeper than depth, each read by read with its pid and depth
// set. It is foregroundGroup over the table. A process that reads as nothing
// has exited since the snapshot and is passed over.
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
