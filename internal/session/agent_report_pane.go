package session

import (
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
)

func (d *Daemon) harnessOutsidePane(cs *connState, sess *Session, target string, harnessPID int) bool {
	if cs != nil && (cs.viaLink || cs.paneOnly || cs.peerPID == os.Getpid()) {
		return false
	}
	if cs != nil && cs.peerPID > 1 && (harnessPID <= 1 || !callerRunsHarness(cs, harnessPID)) {
		harnessPID = cs.peerPID
	}
	if harnessPID <= 1 || harnessPID == os.Getpid() {
		return false
	}
	windowID, root := sess.paneProcess(target)
	if root <= 1 || harnessPID == root {
		return false
	}
	if id, ok := readEnvVarOf(harnessPID, envvars.PaneID); ok && id == windowID {
		if in, known := processInPane(harnessPID, root); known && !in {
			return true
		}
	}
	sess.stateMu.RLock()
	owner := sess.agentHarnessPIDs[windowID]
	_, claimed := sess.agentClaims[windowID]
	sess.stateMu.RUnlock()
	if owner.timed && !owner.exited() {
		return owner.pid != harnessPID && selfOrAncestor(owner.pid, harnessPID)
	}
	info, ok := foregroundProcess(root)
	if !ok || info.pid == harnessPID {
		return false
	}
	if !claimed && !owner.timed {
		var attributed bool
		sess.withWindowState(windowID, func(w WindowState, _ bool) { attributed = w.AgentState != AgentStateNone && w.AgentSessionID != "" })
		if attributed && !plainShell(info) && selfOrAncestor(info.pid, harnessPID) {
			return true
		}
	}
	det, found := d.agentMatcher.identifyDetail(info)
	return found && det.proc.pid > 1 && det.proc.pid != harnessPID && selfOrAncestor(det.proc.pid, harnessPID)
}

func (d *Daemon) harnessLeftPane(cs *connState, sess *Session, target string, harnessPID int) bool {
	if cs == nil || cs.viaLink || cs.paneOnly || cs.peerPID <= 1 || cs.peerPID == os.Getpid() {
		return false
	}
	_, root := sess.paneProcess(target)
	if root <= 1 {
		return false
	}
	if in, known := processInPane(cs.peerPID, root); !known || !in {
		return false
	}
	if parent, _, ok := readProcLineage(cs.peerPID); ok && parent == root {
		return false
	}
	if harnessPID > 1 && callerRunsHarness(cs, harnessPID) {
		if in, known := processInPane(harnessPID, root); !known || in {
			return false
		}
	}
	return true
}

func (s *Session) paneProcess(target string) (string, int) {
	s.stateMu.RLock()
	idx, err := findWindowStateIndex(s.state.Windows, target)
	if err != nil {
		s.stateMu.RUnlock()
		return "", 0
	}
	w := &s.state.Windows[idx]
	id, host, ptyID := w.ID, w.Host, w.PTYID
	s.stateMu.RUnlock()
	if host != "" || ptyID == "" {
		return id, 0
	}
	pty := s.GetPTY(ptyID)
	if pty == nil || pty.IsExited() {
		return id, 0
	}
	return id, pty.ShellPID()
}

func selfOrAncestor(pid, child int) bool {
	for depth := 0; depth <= paneOriginMaxDepth && child > 1; depth++ {
		if child == pid {
			return true
		}
		next, _, ok := readProcLineage(child)
		if !ok {
			return true
		}
		child = next
	}
	return false
}

func processInPane(pid, root int) (in, known bool) {
	if pid == root {
		return true, true
	}
	ppid, tty, ok := readProcLineage(pid)
	if !ok {
		return false, false
	}
	if tty != 0 {
		if _, rootTTY, ok := readProcLineage(root); ok && rootTTY == tty {
			return true, true
		}
	}
	for depth := 0; depth < paneOriginMaxDepth && ppid > 1; depth++ {
		if ppid == root {
			return true, true
		}
		next, _, ok := readProcLineage(ppid)
		if !ok {
			return false, false
		}
		ppid = next
	}
	return false, true
}
