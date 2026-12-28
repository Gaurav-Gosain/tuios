package session

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	portWatchHintDelay   = 300 * time.Millisecond
	portWatchStartDelay  = 1500 * time.Millisecond
	portWatchCoalesce    = 50 * time.Millisecond
	portWatchLocalEvery  = 5 * time.Second
	portWatchQuietEvery  = 60 * time.Second
	portWatchRemoteEvery = 15 * time.Second
	portWatchRemoteCall  = 5 * time.Second
	portWatchMaxPort     = 32767
	portWatchMaxFar      = 64
	portWatchMaxPanes    = 4096
)

// PortSeenPayload is the body of MsgPortSeen: a process in a pane started or
// stopped listening on a TCP port.
type PortSeenPayload struct {
	Session string
	Window  string
	Port    int
	// Addr is the address the socket listens on: 0.0.0.0, ::, 127.0.0.1,
	// ::1 or another address of the machine.
	Addr string
	// Comm is the name of the listening process.
	Comm string
	// Open is true when the port opened and false when it closed.
	Open bool
}

type portOpen struct {
	addr string
	comm string
}

type portPane struct {
	sess       *Session
	window     string
	ptyID      string
	known      map[int]portOpen
	due        time.Time
	every      time.Duration
	lastOutput int64
	sig        uint64
	sigOK      bool
	inFlight   bool
	removed    bool
}

type portWatch struct {
	mu         sync.Mutex
	panes      map[string]*portPane
	stopFn     func() bool
	timerAt    time.Time
	localEpoch time.Time
	running    bool
	stopped    bool

	publish     func(PortSeenPayload)
	clock       func() time.Time
	after       func(time.Duration, func()) func() bool
	fingerprint func() (uint64, bool)
	scanLocal   func(map[int]paneProc) (map[int]paneProc, []listenHit)
	busyCheck   func(*portPane) bool

	timerArms  atomic.Int64
	timerFires atomic.Int64
	fpReads    atomic.Int64
	treeScans  atomic.Int64
	paneChecks atomic.Int64
}

func (w *portWatch) now() time.Time {
	if w.clock != nil {
		return w.clock()
	}
	return time.Now()
}

func (w *portWatch) readFingerprint() (uint64, bool) {
	w.fpReads.Add(1)
	if w.fingerprint != nil {
		return w.fingerprint()
	}
	return listenFingerprint()
}

func (w *portWatch) runLocalScan(roots map[int]paneProc) (map[int]paneProc, []listenHit) {
	w.treeScans.Add(1)
	if w.scanLocal != nil {
		return w.scanLocal(roots)
	}
	owner := paneTrees(roots)
	return owner, listeningSockets(owner)
}

func (w *portWatch) isBusy(p *portPane) bool {
	if w.busyCheck != nil {
		return w.busyCheck(p)
	}
	return p.busyPane()
}

func (w *portWatch) poke(s *Session, window, ptyID string, delay time.Duration) {
	if s == nil || window == "" || ptyID == "" {
		return
	}
	var curOut int64
	if pty := s.GetPTY(ptyID); pty != nil {
		curOut = pty.lastOutput.Load()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	if w.panes == nil {
		w.panes = map[string]*portPane{}
	}
	p := w.panes[window]
	if p == nil {
		if len(w.panes) >= portWatchMaxPanes {
			return
		}
		p = &portPane{sess: s, window: window, ptyID: ptyID, known: map[int]portOpen{}}
		w.panes[window] = p
	}
	if p.ptyID != ptyID || p.sess != s {
		p.removed = true
		p = &portPane{sess: s, window: window, ptyID: ptyID, known: p.known}
		w.panes[window] = p
	}
	p.sigOK = false
	p.every = 0
	p.lastOutput = curOut
	at := w.now().Add(delay)
	if p.due.IsZero() || at.Before(p.due) {
		p.due = at
	}
	w.armLocked()
}

func (w *portWatch) forget(window string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.panes[window]
	if p == nil {
		return
	}
	p.removed = true
	delete(w.panes, window)
	w.armLocked()
}

func (w *portWatch) stop() {
	w.mu.Lock()
	w.stopped = true
	if w.stopFn != nil {
		w.stopFn()
		w.stopFn = nil
	}
	w.timerAt = time.Time{}
	w.mu.Unlock()
}

func (w *portWatch) armLocked() {
	if w.running || w.stopped {
		return
	}
	var next time.Time
	for _, p := range w.panes {
		if p.removed || p.inFlight || p.due.IsZero() {
			continue
		}
		if next.IsZero() || p.due.Before(next) {
			next = p.due
		}
	}
	if next.IsZero() {
		if w.stopFn != nil {
			w.stopFn()
			w.stopFn = nil
		}
		w.timerAt = time.Time{}
		return
	}
	if w.stopFn != nil && !next.Before(w.timerAt) {
		return
	}
	if w.stopFn != nil {
		w.stopFn()
	}
	w.timerAt = next
	wait := max(next.Sub(w.now()), 0)
	w.timerArms.Add(1)
	if w.after != nil {
		w.stopFn = w.after(wait, w.fire)
		return
	}
	t := time.AfterFunc(wait, w.fire)
	w.stopFn = t.Stop
}

func (w *portWatch) fire() {
	w.mu.Lock()
	if w.running || w.stopped {
		w.mu.Unlock()
		return
	}
	w.stopFn = nil
	w.timerAt = time.Time{}
	w.running = true
	w.mu.Unlock()
	w.timerFires.Add(1)
	w.step()
}

func (w *portWatch) step() {
	type localItem struct {
		p     *portPane
		pty   *PTY
		shell int
	}
	type resultItem struct {
		p       *portPane
		pty     *PTY
		changed bool
	}

	w.mu.Lock()
	now := w.now()
	cutoff := now.Add(portWatchCoalesce)
	var due []*portPane
	for _, p := range w.panes {
		if p.removed || p.inFlight || p.due.IsZero() || p.due.After(cutoff) {
			continue
		}
		p.due = time.Time{}
		due = append(due, p)
	}
	w.mu.Unlock()

	var local []localItem
	for _, p := range due {
		pty := p.sess.GetPTY(p.ptyID)
		if pty == nil {
			continue
		}
		if shell := pty.ShellPID(); shell > 0 {
			if portsSupported || w.scanLocal != nil {
				local = append(local, localItem{p: p, pty: pty, shell: shell})
			}
		} else if rp, ok := pty.pty.(*remotePane); ok && rp.fed != nil && rp.id != "" {
			w.mu.Lock()
			p.inFlight = true
			w.mu.Unlock()
			go w.checkRemote(p, pty, rp)
		}
	}

	var results []resultItem
	if len(local) > 0 {
		sig, sigOK := w.readFingerprint()
		var needScan []localItem
		w.mu.Lock()
		for _, item := range local {
			if item.p.removed {
				continue
			}
			w.paneChecks.Add(1)
			if sigOK && item.p.sigOK && item.p.sig == sig {
				results = append(results, resultItem{p: item.p, pty: item.pty})
				continue
			}
			needScan = append(needScan, item)
		}
		w.mu.Unlock()

		if len(needScan) > 0 {
			roots := make(map[int]paneProc, len(needScan))
			for _, item := range needScan {
				roots[item.shell] = paneProc{window: item.p.window}
			}
			owner, hits := w.runLocalScan(roots)
			byWin := make(map[string][]listenHit)
			for _, h := range hits {
				if pp, ok := owner[h.pid]; ok {
					byWin[pp.window] = append(byWin[pp.window], h)
				}
			}
			for _, item := range needScan {
				changed := w.applyHits(item.p, byWin[item.p.window], sig, sigOK, true)
				results = append(results, resultItem{p: item.p, pty: item.pty, changed: changed})
			}
		}
	}

	for _, r := range results {
		w.reschedule(r.p, r.pty, portWatchLocalEvery, r.changed, w.isBusy(r.p))
	}
	w.mu.Lock()
	w.running = false
	w.armLocked()
	w.mu.Unlock()
}

func (w *portWatch) checkRemote(p *portPane, pty *PTY, rp *remotePane) {
	w.paneChecks.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), portWatchRemoteCall)
	hits, err := farPanePorts(ctx, rp)
	cancel()
	changed := err == nil && w.applyHits(p, hits, 0, false, false)
	w.reschedule(p, pty, portWatchRemoteEvery, changed, err != nil || w.isBusy(p))
}

func (w *portWatch) reschedule(p *portPane, pty *PTY, base time.Duration, changed, busy bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	p.inFlight = false
	if p.removed || w.stopped {
		return
	}
	if p.due.IsZero() {
		curOut := pty.lastOutput.Load()
		if changed || curOut != p.lastOutput {
			p.every = 0
		}
		p.lastOutput = curOut
		if len(p.known) > 0 || busy {
			p.every = min(max(p.every*2, base), portWatchQuietEvery)
			p.due = w.nextProbe(base, p.every)
		} else {
			p.every = 0
		}
	}
	w.armLocked()
}

func (w *portWatch) nextProbe(base, every time.Duration) time.Time {
	now := w.now()
	if base != portWatchLocalEvery {
		return now.Add(every)
	}
	if w.localEpoch.IsZero() {
		w.localEpoch = now
	}
	step := min(every/4, base)
	return now.Add(every - now.Sub(w.localEpoch)%step)
}

func (w *portWatch) applyHits(p *portPane, hits []listenHit, sig uint64, sigOK, setSig bool) bool {
	now := collapseListens(hits)
	w.mu.Lock()
	if p.removed || w.stopped {
		w.mu.Unlock()
		return false
	}
	if setSig && p.due.IsZero() {
		p.sig, p.sigOK = sig, sigOK
	}
	var out []PortSeenPayload
	for port, o := range now {
		if _, had := p.known[port]; !had {
			out = append(out, PortSeenPayload{Session: p.sess.Name(), Window: p.window, Port: port, Addr: o.addr, Comm: o.comm, Open: true})
		}
	}
	for port, o := range p.known {
		if _, still := now[port]; !still {
			out = append(out, PortSeenPayload{Session: p.sess.Name(), Window: p.window, Port: port, Addr: o.addr, Comm: o.comm})
		}
	}
	p.known = now
	pub := w.publish
	w.mu.Unlock()
	sortx.SortFunc(out, func(a, b PortSeenPayload) int { return a.Port - b.Port })
	if pub != nil {
		for _, ev := range out {
			pub(ev)
		}
	}
	return len(out) > 0
}

func collapseListens(hits []listenHit) map[int]portOpen {
	out := map[int]portOpen{}
	for _, h := range hits {
		if h.port < 1 || h.port > portWatchMaxPort {
			continue
		}
		cur, ok := out[h.port]
		if !ok || listenRank(h.addr) > listenRank(cur.addr) {
			out[h.port] = portOpen{addr: h.addr, comm: h.comm}
		}
	}
	return out
}

func listenRank(addr string) int {
	ip, err := netip.ParseAddr(addr)
	switch {
	case err != nil:
		return 0
	case ip.IsUnspecified():
		return 3
	case ip.IsLoopback():
		return 2
	}
	return 1
}

func (p *portPane) busyPane() bool {
	pty := p.sess.GetPTY(p.ptyID)
	if pty == nil {
		return false
	}
	if shell := pty.ShellPID(); shell > 0 {
		pgid, ok := readForegroundPGID(shell)
		return ok && pgid > 0 && pgid != shell
	}
	if rp, ok := pty.pty.(*remotePane); ok {
		rp.mu.Lock()
		first := rp.fgAt.IsZero() && !rp.closed
		rp.mu.Unlock()
		info, running := rp.Foreground()
		return first || running && info.pid > 0 && info.pid != info.shellPID
	}
	return false
}

var (
	doubleColonBytes = []byte("::")
	dotZeroDotBytes  = []byte(".0.")
)

func portHintIn(data []byte) bool {
	hasColon := bytes.IndexByte(data, ':') >= 0
	hasDoubleColon := -1
	hasDotZeroDot := -1
	for _, k := range portHintKeys {
		isPort := k[0] == 'p' || k[0] == 'P'
		if !isPort && !hasColon {
			continue
		}
		if k[0] == '[' {
			if hasDoubleColon < 0 {
				if bytes.Index(data, doubleColonBytes) >= 0 {
					hasDoubleColon = 1
				} else {
					hasDoubleColon = 0
				}
			}
			if hasDoubleColon == 0 {
				continue
			}
		} else if k[0] == '1' || k[0] == '0' {
			if hasDotZeroDot < 0 {
				if bytes.Index(data, dotZeroDotBytes) >= 0 {
					hasDotZeroDot = 1
				} else {
					hasDotZeroDot = 0
				}
			}
			if hasDotZeroDot == 0 {
				continue
			}
		}
		i := bytes.Index(data, k)
		for i >= 0 {
			rest := data[i+len(k):]
			if isPort {
				rest = bytes.TrimLeft(rest, " ")
				if len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9' {
					return true
				}
			} else if len(rest) > 1 && rest[0] == ':' && rest[1] >= '0' && rest[1] <= '9' {
				return true
			}
			j := bytes.Index(rest, k)
			if j < 0 {
				break
			}
			i += len(k) + j
		}
	}
	return false
}

var portHintKeys = [][]byte{
	[]byte("localhost"), []byte("127.0.0.1"), []byte("0.0.0.0"), []byte("[::]"), []byte("[::1]"),
	[]byte("port "), []byte("Port "), []byte("PORT "),
}

func (d *Daemon) notePortEvent(s *Session, ev SessionEvent) {
	switch ev.Type {
	case EventOutput:
		if pty := s.GetPTY(ev.PTYID); pty != nil && pty.portHint.Swap(false) {
			d.portWatch.poke(s, ev.Window, ev.PTYID, portWatchHintDelay)
		}
	case EventCommandStarted, EventWindowForeground:
		d.portWatch.poke(s, ev.Window, ev.PTYID, portWatchStartDelay)
	case EventCommandFinished:
		d.portWatch.poke(s, ev.Window, ev.PTYID, portWatchHintDelay)
	case EventWindowClosed:
		d.portWatch.forget(ev.Window)
	}
}

func (d *Daemon) broadcastPortSeen(p PortSeenPayload) {
	LogBasic("Port %d %s in window %s (%q on %q)", p.Port, map[bool]string{true: "opened", false: "closed"}[p.Open], p.Window, p.Comm, p.Addr)
	msg, err := NewMessage(MsgPortSeen, &p)
	if err != nil {
		return
	}
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	for _, cs := range d.clients {
		if pluginAsksReader(cs) {
			d.queueBroadcast(cs, msg, "broadcastPortSeen")
		}
	}
}

func farPanePorts(ctx context.Context, rp *remotePane) ([]listenHit, error) {
	raw, err := rp.fed.Call(ctx, rp.host, "pane-ports", map[string]any{"pane": rp.id})
	if err != nil {
		return nil, err
	}
	var res struct {
		Ports []struct {
			Port int    `json:"port"`
			Addr string `json:"addr"`
			Comm string `json:"comm"`
		} `json:"ports"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	hits := make([]listenHit, 0, min(len(res.Ports), portWatchMaxFar))
	for _, p := range res.Ports[:min(len(res.Ports), portWatchMaxFar)] {
		hits = append(hits, listenHit{port: p.Port, addr: attentionText(p.Addr, 64), comm: attentionText(p.Comm, 64)})
	}
	return hits, nil
}

func (d *Daemon) verbPanePorts(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Pane string `json:"pane"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Pane == "" {
		return nil, invalidParam("pane", "pane-ports needs the pane id that open-pane returned.")
	}
	hp := d.lookupHostedPane(p.Pane)
	if hp == nil {
		return nil, newVerbError(ErrVerbUnknownPane, "this machine is not running a pane called "+echoName(p.Pane)+".")
	}
	type row struct {
		Port int    `json:"port"`
		Addr string `json:"addr"`
		Comm string `json:"comm"`
	}
	rows := make([]row, 0)
	if portsSupported && hp.cmd != nil && hp.cmd.Process != nil {
		shell := hp.cmd.Process.Pid
		for port, o := range collapseListens(listeningSockets(paneTrees(map[int]paneProc{shell: {window: p.Pane}}))) {
			rows = append(rows, row{Port: port, Addr: o.addr, Comm: o.comm})
		}
	}
	sortx.SortFunc(rows, func(a, b row) int { return a.Port - b.Port })
	return map[string]any{"pane": p.Pane, "ports": rows}, nil
}
