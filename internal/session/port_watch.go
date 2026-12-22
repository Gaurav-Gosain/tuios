package session

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/fnv"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	portWatchHintDelay   = 300 * time.Millisecond
	portWatchStartDelay  = 1500 * time.Millisecond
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
	sess    *Session
	window  string
	ptyID   string
	known   map[int]portOpen
	timer   *time.Timer
	due     time.Time
	busy    bool
	again   bool
	sig     uint64
	sigOK   bool
	farAt   time.Time
	removed bool
}

type portWatch struct {
	mu    sync.Mutex
	panes map[string]*portPane
	tick  *time.Timer
	every time.Duration

	publish func(PortSeenPayload)
	clock   func() time.Time
}

func (w *portWatch) now() time.Time {
	if w.clock != nil {
		return w.clock()
	}
	return time.Now()
}

func (w *portWatch) poke(s *Session, window, ptyID string, delay time.Duration) {
	if s == nil || window == "" || ptyID == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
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
	p.ptyID = ptyID
	p.sigOK = false
	w.every = 0
	w.scheduleLocked(p, delay)
}

func (w *portWatch) scheduleLocked(p *portPane, delay time.Duration) {
	if p.busy {
		p.again = true
		return
	}
	at := w.now().Add(delay)
	if p.timer != nil {
		if !p.due.After(at) {
			return
		}
		p.timer.Stop()
	}
	p.due = at
	p.timer = time.AfterFunc(delay, func() { w.run(p) })
}

func (w *portWatch) forget(window string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.panes[window]
	if p == nil {
		return
	}
	p.removed = true
	if p.timer != nil {
		p.timer.Stop()
	}
	delete(w.panes, window)
}

func (w *portWatch) run(p *portPane) {
	w.mu.Lock()
	if p.removed {
		w.mu.Unlock()
		return
	}
	p.timer = nil
	p.busy = true
	w.mu.Unlock()

	w.check(p)

	w.mu.Lock()
	p.busy = false
	if p.again && !p.removed {
		p.again = false
		w.scheduleLocked(p, portWatchHintDelay)
	}
	w.armTickLocked()
	w.mu.Unlock()
}

func (w *portWatch) check(p *portPane) {
	pty := p.sess.GetPTY(p.ptyID)
	if pty == nil {
		return
	}
	var hits []listenHit
	if shell := pty.ShellPID(); shell > 0 {
		if !portsSupported {
			return
		}
		sig, ok := listenFingerprint()
		w.mu.Lock()
		same := ok && p.sigOK && p.sig == sig
		w.mu.Unlock()
		if same {
			return
		}
		hits = listeningSockets(paneTrees(map[int]paneProc{shell: {window: p.window}}))
		w.mu.Lock()
		p.sig, p.sigOK = sig, ok
		w.mu.Unlock()
	} else if rp, ok := pty.pty.(*remotePane); ok && rp.fed != nil && rp.id != "" {
		ctx, cancel := context.WithTimeout(context.Background(), portWatchRemoteCall)
		got, err := farPanePorts(ctx, rp)
		cancel()
		w.mu.Lock()
		p.farAt = w.now()
		w.mu.Unlock()
		if err != nil {
			return
		}
		hits = got
	} else {
		return
	}
	now := collapseListens(hits)
	w.mu.Lock()
	if p.removed {
		w.mu.Unlock()
		return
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
	if len(out) > 0 {
		w.every = 0
	}
	pub := w.publish
	w.mu.Unlock()
	slices.SortFunc(out, func(a, b PortSeenPayload) int { return a.Port - b.Port })
	if pub != nil {
		for _, ev := range out {
			pub(ev)
		}
	}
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

func (w *portWatch) armTickLocked() {
	if w.tick != nil || !w.wantTickLocked() {
		return
	}
	w.every = min(max(w.every*2, portWatchLocalEvery), portWatchQuietEvery)
	w.tick = time.AfterFunc(w.every, w.onTick)
}

func (w *portWatch) wantTickLocked() bool {
	for _, p := range w.panes {
		if len(p.known) > 0 || p.busyPane() {
			return true
		}
	}
	return false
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
	if info, running, remote := pty.remoteForeground(); remote {
		return running && info.pid > 0 && info.pid != info.shellPID
	}
	return false
}

func (w *portWatch) onTick() {
	w.mu.Lock()
	w.tick = nil
	now := w.now()
	for _, p := range w.panes {
		if p.busy || p.timer != nil {
			continue
		}
		if len(p.known) == 0 && !p.busyPane() {
			continue
		}
		pty := p.sess.GetPTY(p.ptyID)
		if pty == nil {
			continue
		}
		if pty.ShellPID() <= 0 && now.Sub(p.farAt) < portWatchRemoteEvery {
			continue
		}
		w.scheduleLocked(p, 0)
	}
	w.armTickLocked()
	w.mu.Unlock()
}

func listenFingerprintOf(ids []uint64) uint64 {
	slices.Sort(ids)
	h := fnv.New64a()
	var b [8]byte
	for _, id := range ids {
		for i := range b {
			b[i] = byte(id >> (8 * i))
		}
		_, _ = h.Write(b[:])
	}
	return h.Sum64()
}

func portHintIn(data []byte) bool {
	for _, k := range portHintKeys {
		i := bytes.Index(data, k)
		for i >= 0 {
			rest := data[i+len(k):]
			if k[0] == 'p' || k[0] == 'P' {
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
	slices.SortFunc(rows, func(a, b row) int { return a.Port - b.Port })
	return map[string]any{"pane": p.Pane, "ports": rows}, nil
}
