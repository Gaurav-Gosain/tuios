package session

import (
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

type callerKind int

const (
	callerNobody callerKind = iota
	callerPane
	callerProgram
	callerSomePane
	callerPerson
)

type caller struct {
	kind   callerKind
	window string
	via    string
	hosted string
}

func (c caller) pane() (fromPane bool, window string) {
	return c.kind != callerPerson, c.window
}

func (d *Daemon) peerPane(cs *connState) caller {
	if cs == nil {
		return caller{kind: callerPerson}
	}
	if d.peerChanged(cs) {
		return caller{}
	}
	if window, via := boundPane(cs); window != "" {
		return d.openPaneCaller(window, via)
	}
	if w := cs.panePlaced.Load(); w != nil {
		return d.openPaneCaller(*w, "pid")
	}
	if place := d.approvalPeer.Load(); place != nil {
		if fromPane, window := (*place)(cs); window != "" {
			return caller{kind: callerPane, window: window, via: "pid"}
		} else if fromPane && d.hostedPaneOfPeer(cs) == "" {
			return caller{}
		}
	}
	return d.placePeer(cs)
}

func (d *Daemon) openPaneCaller(window, via string) caller {
	if !d.paneIsOpen(window) {
		return caller{}
	}
	return caller{kind: callerPane, window: window, via: via}
}

func (d *Daemon) placePeer(cs *connState) caller {
	if id := d.hostedPaneOfPeer(cs); id != "" {
		return caller{kind: callerPane, via: "pid", hosted: id}
	}
	if cs.peerUnread {
		return caller{}
	}
	if !d.connFromPane(cs) || d.approvalPeer.Load() != nil {
		return caller{kind: callerPerson}
	}
	if window := d.paneAbove(cs.peerPID); window != "" {
		cs.panePlaced.Store(&window)
		return d.openPaneCaller(window, "pid")
	}
	if j := d.paneJob.Load(); j != nil && !cs.viaLink && isLocalSocket(cs.conn) {
		return caller{kind: callerSomePane, via: "pid"}
	}
	if d.pluginOfPeer(cs) != nil || d.hookOfPeer(cs) || d.inExecGroup(cs.peerPID) {
		return caller{kind: callerProgram, via: "pid"}
	}
	if cs.fromPaneWhy != paneOriginEnv {
		return caller{}
	}
	if _, claims := d.paneClaim(cs.peerEnv); !claims {
		return caller{kind: callerPerson}
	}
	if cs.byClient {
		return caller{kind: callerProgram, via: "pid"}
	}
	return caller{}
}

func (d *Daemon) paneClaim(env procinfo.Env) (proved string, claims bool) {
	id, _ := env.Get(envvars.PaneID)
	window, _ := env.Get(envvars.WindowID)
	token, _ := env.Get(envvars.PaneToken)
	if token != "" {
		for _, open := range append([]string{id, window}, d.manager.grants.windows()...) {
			if d.manager.VerifyPaneToken(open, token) && d.paneIsOpen(open) {
				proved = open
				break
			}
		}
	}
	for _, named := range []string{id, window} {
		if named != proved && d.paneIsOpen(named) {
			return "", true
		}
	}
	return proved, proved != ""
}

func (d *Daemon) unprovedPane(cs *connState) string {
	if !cs.peerEnvOK {
		return ""
	}
	if proved, claims := d.paneClaim(cs.peerEnv); proved != "" || !claims {
		return ""
	}
	for _, name := range []string{envvars.PaneID, envvars.WindowID} {
		if id, _ := cs.peerEnv.Get(name); d.paneIsOpen(id) {
			return id
		}
	}
	return ""
}

func (d *Daemon) belowPersonsClient(cs *connState) bool {
	clients := map[int]*connState{}
	d.clientsMu.RLock()
	for _, c := range d.clients {
		if c != cs && c.peerPID > 1 && c.peerStartOK && !c.viaLink {
			clients[c.peerPID] = c
		}
	}
	d.clientsMu.RUnlock()
	read := d.procLink()
	pid, _, last, ok := read(cs.peerPID)
	if !ok || cs.peerStartOK && last != cs.peerStart {
		return false
	}
	for range paneOriginMaxDepth {
		up, _, start, ok := read(pid)
		if !ok || pid <= 1 || start > last {
			return false
		}
		if c := clients[pid]; c != nil && c.peerStart == start && d.isPersonsClient(c) {
			return true
		}
		pid, last = up, start
	}
	return false
}

func (d *Daemon) isPersonsClient(c *connState) bool {
	c.mu.Lock()
	attached := c.attached && c.isTUIClient
	c.mu.Unlock()
	return attached && d.peerPane(c).kind == callerPerson
}

func (d *Daemon) callerIsNobody(cs *connState) bool {
	if cs == nil || cs.viaLink || cs.paneOnly {
		return false
	}
	if d.peerChanged(cs) {
		return true
	}
	return cs.tokenBound.Load() == nil && cs.pluginBound.Load() == nil && d.peerPane(cs).kind == callerNobody
}

func (d *Daemon) bindPeerPaneToken(cs *connState) {
	if cs.viaLink || cs.paneOnly || !cs.peerEnvOK || cs.pluginBound.Load() != nil {
		return
	}
	id, claims := d.paneClaim(cs.peerEnv)
	if claims && id == "" && d.connFromPane(cs) && cs.fromPaneWhy == paneOriginEnv {
		cs.byClient = d.belowPersonsClient(cs)
	}
	if id == "" || !d.tokenMayPlace(cs) {
		return
	}
	if d.peerPane(cs).window == "" {
		cs.paneBound.Store(&id)
	}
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

func (d *Daemon) paneIsOpen(window string) bool {
	if _, runs := d.manager.grants.lookup(window); !runs {
		return false
	}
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

func (d *Daemon) tokenMayPlace(cs *connState) bool {
	if d.peerChanged(cs) {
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
