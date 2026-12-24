package session

import (
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func (d *Daemon) peerPane(cs *connState) (fromPane bool, window string) {
	if cs == nil {
		return false, ""
	}
	window, _ = boundPane(cs)
	if w := cs.panePlaced.Load(); w != nil && window == "" {
		window = *w
	}
	if place := d.approvalPeer.Load(); place != nil && window == "" {
		if fromPane, window = (*place)(cs); cs.peerStartOK && d.peerChanged(cs) {
			window = ""
		}
		return fromPane, window
	}
	if window == "" {
		if fromPane, window = d.placePeer(cs); !fromPane {
			return false, ""
		}
	}
	if d.placeLapsed(cs) {
		return true, ""
	}
	return true, window
}

func (d *Daemon) placePeer(cs *connState) (fromPane bool, window string) {
	if !d.connFromPane(cs) {
		return false, ""
	}
	if d.peerChanged(cs) {
		return true, ""
	}
	window = d.paneAbove(cs.peerPID)
	if window != "" {
		cs.panePlaced.Store(&window)
	}
	return true, window
}

func boundPane(cs *connState) (window, via string) {
	if cs == nil {
		return "", ""
	}
	if w := cs.paneBound.Load(); w != nil {
		return *w, "token"
	}
	if sc := cs.scope.Load(); sc != nil && sc.window != "" {
		return sc.window, sc.via
	}
	return "", ""
}

func paneIsBound(cs *connState) bool {
	window, _ := boundPane(cs)
	return window != ""
}

func placedVia(cs *connState) string {
	if _, via := boundPane(cs); via != "" {
		return via
	}
	return "pid"
}

func (d *Daemon) placeLapsed(cs *connState) bool {
	if d.peerChanged(cs) {
		return true
	}
	window, via := boundPane(cs)
	return via == "token" && !d.paneIsOpen(window)
}

func (d *Daemon) paneIsOpen(window string) bool {
	for _, sess := range d.manager.AllSessions() {
		if sess.holdsWindowID(window) || sess.startsWindow(window) {
			return true
		}
	}
	return false
}

func (s *Session) startsWindow(window string) bool {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	for _, p := range s.ptys {
		if p.windowID == window && !p.IsExited() {
			return true
		}
	}
	return false
}

func (d *Daemon) paneAbove(pid int) string {
	shells := d.localPaneShells()
	chain := []int{pid}
	for cur, depth := pid, 0; depth < paneOriginMaxDepth; depth++ {
		ppid, _, ok := readProcLineage(cur)
		if !ok || ppid <= 1 {
			break
		}
		chain = append(chain, ppid)
		cur = ppid
	}
	if m, ok := matchPaneByProcess(shells, 0, chain); ok {
		return m.pane.windowID
	}
	if _, tty, ok := readProcLineage(pid); ok && tty != 0 {
		for _, sh := range shells {
			if _, shTTY, ok := readProcLineage(sh.shellPID); ok && shTTY == tty {
				return sh.windowID
			}
		}
	}
	if w := d.spawnRootOf(pid, 0, true); w.found && w.root.kind == spawnPane {
		return w.root.id
	}
	return ""
}

func (d *Daemon) paneHint(cs *connState) (window, via string) {
	if window, via = boundPane(cs); window != "" {
		return window, via
	}
	if w := cs.panePlaced.Load(); w != nil {
		return *w, "pid"
	}
	if d.approvalPeer.Load() != nil || cs.peerPID <= 0 || d.startedByDaemon(cs) {
		return "", "pid"
	}
	id, ok := cs.peerEnv.Get(envvars.PaneID)
	if !cs.peerEnvOK {
		id, ok = procinfo.EnvVar(cs.peerPID, envvars.PaneID)
	}
	if !ok || id == "" {
		return "", "pid"
	}
	if _, known := d.manager.grants.lookup(id); !known && !d.holdsWindow(id) {
		return "", "pid"
	}
	return id, "env"
}

func (d *Daemon) unplacedAuthority(cs *connState) *paneAuth {
	hint, via := d.paneHint(cs)
	held := d.manager.grants.defaults()
	if d.placeLapsed(cs) {
		held = d.manager.grants.strictDefaults()
	} else if hint == "" && cs.fromPaneWhy == paneOriginEnv {
		return nil
	}
	if hint != "" {
		if g, _ := d.manager.grants.effective(hint); !g.Covers(held) {
			held = held.expand() & g.expand()
		}
	}
	return &paneAuth{window: unplacedWindow, via: via, grants: held}
}

func (d *Daemon) tokenMayPlace(cs *connState) bool {
	if d.placeLapsed(cs) {
		return false
	}
	if !d.connFromPane(cs) || d.approvalPeer.Load() != nil {
		return true
	}
	switch cs.fromPaneWhy {
	case paneOriginUnreadable, paneOriginChanged, paneOriginPlugin:
		return false
	}
	return d.hostedPaneOfPeer(cs) == ""
}

func processOnPaneTerminal() bool {
	_, tty, ok := readProcLineage(os.Getpid())
	return ok && tty != 0 && isTerminalDevice(os.Getenv(envvars.PaneTTY), tty)
}
