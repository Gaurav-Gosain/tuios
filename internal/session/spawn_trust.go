package session

import (
	"os"
	"os/exec"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/procprio"
)

type spawnKind uint8

const (
	spawnDaemon spawnKind = iota + 1
	spawnPane
	spawnHosted
	spawnHook
)

type spawnRoot struct {
	kind spawnKind
	pid  int
	id   string
}

type spawnWalk struct {
	root     spawnRoot
	found    bool
	broken   bool
	readable bool
	tty      int64
}

type procLinkFunc func(pid int) (ppid int, tty int64, start uint64, ok bool)

func (d *Daemon) procLink() procLinkFunc {
	if fake := d.hookProc; fake != nil {
		return func(pid int) (int, int64, uint64, bool) {
			ppid, start, ok := fake(pid)
			return ppid, 0, start, ok
		}
	}
	return readProcLink
}

func (d *Daemon) startedByDaemon(cs *connState) bool {
	if cs == nil || cs.peerPID <= 0 {
		return false
	}
	start := uint64(0)
	if cs.peerStartOK {
		start = cs.peerStart
	}
	w := d.spawnRootOf(cs.peerPID, start, true)
	return (w.found && (w.root.kind == spawnDaemon || w.root.kind == spawnHook)) || d.inDaemonGroup(cs.peerPID)
}

func (d *Daemon) startExecGroup(cmd *exec.Cmd) error {
	d.execGroupsMu.Lock()
	defer d.execGroupsMu.Unlock()
	if err := procprio.Start(cmd); err != nil {
		return err
	}
	if d.execGroups == nil {
		d.execGroups = make(map[int]uint64)
	}
	d.execGroups[cmd.Process.Pid], _ = procinfo.StartTime(cmd.Process.Pid)
	return nil
}

func (d *Daemon) forgetExecGroup(pgid int) {
	d.execGroupsMu.Lock()
	delete(d.execGroups, pgid)
	d.execGroupsMu.Unlock()
}

func (d *Daemon) inExecGroup(pid int) bool {
	pgid, sid, ok := procGroupOf(pid)
	if !ok {
		return false
	}
	d.execGroupsMu.Lock()
	defer d.execGroupsMu.Unlock()
	return d.leadsExecLocked(pgid) || d.leadsExecLocked(sid)
}

func (d *Daemon) leadsExecLocked(pid int) bool {
	start, known := d.execGroups[pid]
	if !known {
		return false
	}
	now, runs := procinfo.StartTime(pid)
	return !runs || now == start
}

func (d *Daemon) inDaemonGroup(pid int) bool {
	if d.sharedProcess || pid <= 0 {
		return false
	}
	if d.inExecGroup(pid) {
		return true
	}
	pgid, sid, ok := procGroupOf(pid)
	if !ok {
		return false
	}
	hookStart := d.hookStarts
	if hookStart == nil {
		hookStart = d.hooks.HookStart
	}
	if _, ok := hookStart(pgid); ok {
		return true
	}
	self := d.selfPID
	selfPgid, selfSid, ok := procGroupOf(self)
	if !ok {
		return false
	}
	return (selfPgid == self && pgid == self) || (selfSid == self && sid == self)
}

func (d *Daemon) spawnRootOf(pid int, start uint64, nearest bool) spawnWalk {
	ppid, tty, st, ok := d.procLink()(pid)
	if !ok {
		return spawnWalk{}
	}
	if start != 0 {
		st = start
	}
	w := d.spawnRootFrom(pid, st, ppid, nearest)
	w.readable, w.tty = true, tty
	return w
}

type chainLink struct {
	pid   int
	start uint64
}

func (d *Daemon) spawnRootFrom(pid int, st uint64, ppid int, nearest bool) spawnWalk {
	var w spawnWalk
	read := d.procLink()
	hookStart := d.hookStarts
	if hookStart == nil {
		hookStart = d.hooks.HookStart
	}
	var chain [paneOriginMaxDepth]chainLink
	n := 0
	for cur := pid; n < paneOriginMaxDepth && cur > 0; {
		if !d.sharedProcess && cur == d.selfPID {
			w.root, w.found = spawnRoot{kind: spawnDaemon, pid: cur}, true
			break
		}
		if n > 0 {
			if cur == 1 {
				break
			}
			next, _, start, ok := read(cur)
			if !ok {
				break
			}
			if start > st {
				w.broken = true
				break
			}
			ppid, st = next, start
		}
		chain[n] = chainLink{pid: cur, start: st}
		n++
		if hs, ok := hookStart(cur); ok && hs == st {
			w.root, w.found = spawnRoot{kind: spawnHook, pid: cur}, true
			return w
		}
		cur = ppid
	}
	if w.found && !nearest {
		return w
	}
	if r, ok := d.nearestPaneRoot(chain[:n]); ok {
		w.root, w.found, w.broken = r, true, false
	}
	return w
}

func (d *Daemon) nearestPaneRoot(chain []chainLink) (spawnRoot, bool) {
	if len(chain) == 0 {
		return spawnRoot{}, false
	}
	best, found := len(chain), spawnRoot{}
	match := func(kind spawnKind, pid int, start uint64, id string) {
		if pid <= 0 || start == 0 {
			return
		}
		for i := range chain[:best] {
			if chain[i].pid == pid && chain[i].start == start {
				best, found = i, spawnRoot{kind: kind, pid: pid, id: id}
				return
			}
		}
	}
	for _, sess := range d.manager.AllSessions() {
		sess.ptysMu.RLock()
		for _, pty := range sess.ptys {
			if pty.proc != nil {
				match(spawnPane, pty.proc.Pid, pty.procStart, pty.windowID)
			}
		}
		sess.ptysMu.RUnlock()
	}
	d.hostedPanesMu.Lock()
	for id, hp := range d.hostedPanes {
		if hp.cmd != nil && hp.cmd.Process != nil {
			match(spawnHosted, hp.cmd.Process.Pid, hp.procStart, id)
		}
	}
	d.hostedPanesMu.Unlock()
	return found, best < len(chain)
}

func processStart(p *os.Process) uint64 {
	if p == nil {
		return 0
	}
	st, _ := procinfo.StartTime(p.Pid)
	return st
}
