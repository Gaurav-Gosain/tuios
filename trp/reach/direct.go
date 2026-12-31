package reach

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"time"

	"tuios.dev/trp/msg"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

// PathLabel is the TLS exporter label of the key of the punch packets.
const PathLabel = "EXPORTER-tuios-path"

// Limits of the search for a direct path.
const (
	// MaxCandidates is the most addresses in one Paths message.
	MaxCandidates = 16
	// PingsPerCandidate is the most pings to one candidate of a message.
	PingsPerCandidate = 5
)

const (
	maxExtra    = 4
	pingLife    = 5 * time.Second
	roundEvery  = time.Second
	askAfter    = time.Second
	askEvery    = 300 * time.Millisecond
	askTimes    = 3
	nudgeEvery  = 50 * time.Millisecond
	stunWait    = time.Second
	stunAgain   = 400 * time.Millisecond
	seenFor     = 5 * time.Minute
	maxSeen     = 4
	maxDirect   = 4096
	udpReadSize = 2048
)

const (
	punchPing  = 1
	punchPong  = 2
	roleClient = 0
	roleServer = 1
	idLen      = 8
	txidLen    = 12
	addrLen    = 18
	macLen     = 16
	txidAt     = 6 + idLen
	bodyAt     = txidAt + txidLen
	macAt      = bodyAt + addrLen
	punchLen   = macAt + macLen
)

var punchMagic = [4]byte{0x3d, 'T', 'R', 'P'}

type direct struct {
	udp    *net.UDPConn
	meets  map[NodeAddr]*Meeting
	ids    map[[idLen]byte]*Meeting
	from   map[netip.AddrPort]NodeAddr
	stuns  map[[txidLen]byte]chan netip.AddrPort
	seen   map[netip.AddrPort]time.Time
	ended  bool
	now    chan struct{}
	usable func(netip.Addr) bool
	locals func() []netip.Addr
}

func newDirect() direct {
	return direct{
		meets:  map[NodeAddr]*Meeting{},
		ids:    map[[idLen]byte]*Meeting{},
		from:   map[netip.AddrPort]NodeAddr{},
		stuns:  map[[txidLen]byte]chan netip.AddrPort{},
		seen:   map[netip.AddrPort]time.Time{},
		now:    make(chan struct{}),
		usable: usableAddr,
		locals: localAddrs,
	}
}

func usableAddr(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsLoopback() && !a.IsLinkLocalUnicast()
}

func localAddrs() []netip.Addr {
	found, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, a := range found {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out
}

type sentPing struct {
	at time.Time
	to netip.AddrPort
}

// Meeting looks for a direct path for one connection that runs through a
// relay. Each peer sends its addresses (Offer) on the control stream of the
// connection, and pings the addresses of the other (Answer). When a pong comes
// back, the packets of this peer go on the direct path. QUIC does not notice:
// the address of the peer stays its node id. When the direct path goes silent,
// the packets go through the relay again.
type Meeting struct {
	p    *PathConn
	peer NodeAddr
	role byte
	id   [idLen]byte
	key  [32]byte

	mine   uint64
	nudged time.Time
	theirs uint64
	cands  []netip.AddrPort
	round  chan struct{}
	began  time.Time
	sent   map[[txidLen]byte]sentPing

	path     netip.AddrPort
	heard    time.Time
	asked    int
	firstAsk time.Time
	lastAsk  time.Time
}

// Meet starts a Meeting for c, a connection that runs on p after its handshake.
// client says which end this peer is. It replaces an earlier Meeting with
// the same peer. End it when c ends.
func (p *PathConn) Meet(c transport.Conn, client bool) (*Meeting, error) {
	peer, ok := c.RemoteAddr().(NodeAddr)
	if !ok {
		return nil, errNoMeeting
	}
	ekm, err := c.ExportKeyingMaterial(PathLabel, nil, idLen+32)
	if err != nil {
		return nil, err
	}
	m := &Meeting{p: p, peer: peer, role: roleServer, sent: map[[txidLen]byte]sentPing{}}
	if client {
		m.role = roleClient
	}
	copy(m.id[:], ekm)
	copy(m.key[:], ekm[idLen:])
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.meets[peer]; old != nil {
		p.endLocked(old)
	}
	p.meets[peer], p.ids[m.id] = m, m
	return m, nil
}

func (p *PathConn) endLocked(m *Meeting) {
	if p.meets[m.peer] == m {
		delete(p.meets, m.peer)
	}
	if p.ids[m.id] == m {
		delete(p.ids, m.id)
	}
	if m.round != nil {
		close(m.round)
		m.round = nil
	}
	for a, n := range p.from {
		if n == m.peer {
			delete(p.from, a)
		}
	}
}

// End forgets the Meeting and its direct path.
func (m *Meeting) End() {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	if m.p.ids[m.id] == m {
		m.p.endLocked(m)
	}
}

// Direct is the address of the direct path to peer, and whether there is one.
func (p *PathConn) Direct(peer NodeAddr) (netip.AddrPort, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m := p.meets[peer]; m != nil && m.path.IsValid() {
		return m.path, true
	}
	return netip.AddrPort{}, false
}

// Hurry ends the wait of each relay connection that is about to try again.
func (p *PathConn) Hurry() {
	for range p.links {
		select {
		case p.now <- struct{}{}:
		default:
			return
		}
	}
}

// Offer returns the body of a Paths message with the addresses of this peer
// now. It asks the STUN servers and waits for them for at most one second.
func (m *Meeting) Offer(ctx context.Context) ([]byte, error) {
	cands, err := m.p.candidates(ctx)
	if err != nil {
		return nil, err
	}
	m.p.mu.Lock()
	m.mine++
	out := msg.Paths{Generation: m.mine, Candidates: cands}
	m.p.mu.Unlock()
	return out.AppendProto(nil), nil
}

// Answer reads a Paths message of the peer and starts to ping its addresses.
// It ignores a message that is not newer than the last one.
func (m *Meeting) Answer(body []byte) error {
	var in msg.Paths
	if err := in.Unmarshal(body); err != nil {
		return err
	}
	if len(in.Candidates) > MaxCandidates {
		return session.ErrProtocol
	}
	var cands []netip.AddrPort
	for _, c := range in.Candidates {
		ip, ok := netip.AddrFromSlice(c.Ip)
		if !ok || c.Port == 0 || c.Port > 65535 {
			return session.ErrProtocol
		}
		a := netip.AddrPortFrom(ip.Unmap(), uint16(c.Port))
		if m.p.usable(a.Addr()) && !slices.Contains(cands, a) {
			cands = append(cands, a)
		}
	}
	if err := m.p.openDirect(); err != nil {
		return err
	}
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	if in.Generation <= m.theirs || m.p.ids[m.id] != m || m.p.ended {
		return nil
	}
	m.theirs, m.cands = in.Generation, cands
	if m.round != nil {
		close(m.round)
	}
	round := make(chan struct{})
	m.round = round
	wait := time.Until(m.began.Add(roundEvery))
	m.p.wg.Go(func() {
		if m.pause(round, wait) {
			m.pingAll(round)
		}
	})
	return nil
}

func (m *Meeting) pause(round chan struct{}, d time.Duration) bool {
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-round:
			return false
		case <-m.p.ctx.Done():
			return false
		}
	}
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	if m.round != round {
		return false
	}
	m.began = time.Now()
	return true
}

func (m *Meeting) pingAll(round chan struct{}) {
	wait := 100 * time.Millisecond
	for range PingsPerCandidate {
		now := time.Now()
		m.p.mu.Lock()
		if m.round != round {
			m.p.mu.Unlock()
			return
		}
		if m.path.IsValid() && now.Sub(m.heard) < askAfter {
			m.p.mu.Unlock()
			return
		}
		type out struct {
			b  []byte
			to netip.AddrPort
		}
		var outs []out
		for _, a := range m.cands {
			outs = append(outs, out{m.pingLocked(a, now), a})
		}
		udp := m.p.udp
		m.p.mu.Unlock()
		for _, o := range outs {
			_, _ = udp.WriteToUDPAddrPort(o.b, o.to)
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-round:
			t.Stop()
			return
		case <-m.p.ctx.Done():
			t.Stop()
			return
		}
		wait *= 2
	}
}

func (m *Meeting) packet(typ byte, txid [txidLen]byte, observed netip.AddrPort) []byte {
	b := make([]byte, macAt, punchLen)
	copy(b, punchMagic[:])
	b[4], b[5] = typ, m.role
	copy(b[6:], m.id[:])
	copy(b[txidAt:], txid[:])
	if observed.IsValid() {
		ip := observed.Addr().As16()
		copy(b[bodyAt:], ip[:])
		b[bodyAt+16], b[bodyAt+17] = byte(observed.Port()>>8), byte(observed.Port())
	}
	return append(b, m.mac(b)...)
}

func (m *Meeting) mac(b []byte) []byte {
	h := hmac.New(sha256.New, m.key[:])
	_, _ = h.Write(b)
	return h.Sum(nil)[:macLen]
}

func (m *Meeting) pingLocked(to netip.AddrPort, now time.Time) []byte {
	for id, s := range m.sent {
		if now.Sub(s.at) > pingLife {
			delete(m.sent, id)
		}
	}
	var txid [txidLen]byte
	_, _ = rand.Read(txid[:])
	m.sent[txid] = sentPing{at: now, to: to}
	return m.packet(punchPing, txid, netip.AddrPort{})
}

func isPunch(b []byte) bool { return len(b) >= 4 && [4]byte(b) == punchMagic }

func (p *PathConn) onPunch(b []byte, src netip.AddrPort) {
	if len(b) != punchLen {
		return
	}
	now := time.Now()
	p.mu.Lock()
	m := p.ids[[idLen]byte(b[6:])]
	if m == nil || b[5] == m.role || !hmac.Equal(m.mac(b[:macAt]), b[macAt:]) {
		p.mu.Unlock()
		return
	}
	txid := [txidLen]byte(b[txidAt:])
	var reply, ping []byte
	switch b[4] {
	case punchPing:
		p.learnLocked(src, m.peer)
		reply = m.packet(punchPong, txid, src)
		if !m.path.IsValid() {
			if !slices.Contains(m.cands, src) && len(m.cands) < MaxCandidates+maxExtra {
				m.cands = append(m.cands, src)
			}
			if now.Sub(m.nudged) >= nudgeEvery {
				m.nudged = now
				ping = m.pingLocked(src, now)
			}
		}
	case punchPong:
		s, ok := m.sent[txid]
		delete(m.sent, txid)
		if !ok || now.Sub(s.at) > pingLife {
			break
		}
		p.learnLocked(src, m.peer)
		p.noteSeenLocked(b[bodyAt:macAt], now)
		if m.path != src && m.path.IsValid() && now.Sub(m.heard) < askAfter {
			break
		}
		if m.path != src {
			m.path = src
			p.notifyLocked()
			p.cfg.Logf("trp: found a direct path to %s", m.peer.short())
		}
		m.heard, m.asked = now, 0
	}
	udp := p.udp
	p.mu.Unlock()
	for _, out := range [][]byte{reply, ping} {
		if out != nil {
			_, _ = udp.WriteToUDPAddrPort(out, src)
		}
	}
}

func (a NodeAddr) short() string { return a.String()[:10] }

func (p *PathConn) learnLocked(src netip.AddrPort, peer NodeAddr) {
	if _, ok := p.from[src]; !ok && len(p.from) >= maxDirect {
		clear(p.from)
	}
	p.from[src] = peer
}

func (p *PathConn) noteSeenLocked(b []byte, now time.Time) {
	a := netip.AddrPortFrom(netip.AddrFrom16([16]byte(b)).Unmap(), uint16(b[16])<<8|uint16(b[17]))
	if a.Port() == 0 || !p.usable(a.Addr()) {
		return
	}
	for o, at := range p.seen {
		if now.Sub(at) > seenFor || len(p.seen) >= maxSeen {
			delete(p.seen, o)
		}
	}
	p.seen[a] = now
}

func (p *PathConn) writeDirect(b []byte, peer NodeAddr) bool {
	now := time.Now()
	p.mu.Lock()
	m := p.meets[peer]
	if m == nil || !m.path.IsValid() {
		p.mu.Unlock()
		return false
	}
	var ping []byte
	if now.Sub(m.heard) >= askAfter {
		if m.asked >= askTimes && now.Sub(m.firstAsk) >= askAfter && p.upLocked() {
			p.loseLocked(m)
			p.mu.Unlock()
			return false
		}
		if m.asked == 0 || now.Sub(m.lastAsk) >= askEvery {
			if m.asked == 0 {
				m.firstAsk = now
			}
			m.asked++
			m.lastAsk = now
			ping = m.pingLocked(m.path, now)
		}
	}
	to, udp := m.path, p.udp
	p.mu.Unlock()
	if ping != nil {
		_, _ = udp.WriteToUDPAddrPort(ping, to)
	}
	if _, err := udp.WriteToUDPAddrPort(b, to); err != nil {
		p.mu.Lock()
		if m.path == to {
			p.loseLocked(m)
		}
		p.mu.Unlock()
		return false
	}
	return true
}

func (p *PathConn) loseLocked(m *Meeting) {
	m.path, m.asked = netip.AddrPort{}, 0
	p.notifyLocked()
	p.cfg.Logf("trp: lost the direct path to %s. The relay carries the packets", m.peer.short())
}

func (p *PathConn) openDirect() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return net.ErrClosed
	}
	if p.udp != nil {
		return nil
	}
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		return err
	}
	_ = udp.SetReadBuffer(2 << 20)
	_ = udp.SetWriteBuffer(2 << 20)
	p.udp = udp
	p.wg.Go(func() { p.readDirect(udp) })
	return nil
}

func (p *PathConn) closeDirect() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ended = true
	if p.udp != nil {
		_ = p.udp.Close()
	}
}

func (p *PathConn) readDirect(udp *net.UDPConn) {
	buf := make([]byte, udpReadSize)
	var pause time.Duration
	for {
		n, src, err := udp.ReadFromUDPAddrPort(buf)
		if p.ctx.Err() != nil {
			return
		}
		if err != nil {
			pause = min(max(2*pause, time.Millisecond), time.Second)
			select {
			case <-time.After(pause):
			case <-p.ctx.Done():
				return
			}
			continue
		}
		pause = 0
		b := buf[:n]
		src = netip.AddrPortFrom(src.Addr().Unmap().WithZone(""), src.Port())
		switch {
		case n == 0:
		case isPunch(b):
			p.onPunch(b, src)
		case relay.IsSTUN(b):
			p.onSTUN(b)
		case b[0] < 0x40:
		default:
			p.onDirectPacket(b, src)
		}
	}
}

func (p *PathConn) onDirectPacket(b []byte, src netip.AddrPort) {
	p.mu.Lock()
	peer, ok := p.from[src]
	if m := p.meets[peer]; ok && m != nil && m.path == src {
		m.heard, m.asked = time.Now(), 0
	}
	p.mu.Unlock()
	if !ok {
		return
	}
	select {
	case p.in <- packet{from: peer, data: slices.Clone(b)}:
	default:
	}
}

func (p *PathConn) onSTUN(b []byte) {
	txid, addr, ok := relay.ParseSTUNAnswer(b)
	if !ok {
		return
	}
	p.mu.Lock()
	ch := p.stuns[txid]
	delete(p.stuns, txid)
	p.mu.Unlock()
	if ch != nil {
		ch <- addr
	}
}

func (p *PathConn) candidates(ctx context.Context) ([]msg.Candidate, error) {
	if err := p.openDirect(); err != nil {
		return nil, err
	}
	port := uint16(p.udp.LocalAddr().(*net.UDPAddr).Port)
	var out []msg.Candidate
	have := map[netip.AddrPort]bool{}
	add := func(a netip.AddrPort, kind msg.CandidateKind) {
		if have[a] || len(out) >= MaxCandidates || !p.usable(a.Addr()) {
			return
		}
		have[a] = true
		ip := a.Addr().As16()
		out = append(out, msg.Candidate{Ip: ip[:], Port: uint32(a.Port()), Kind: kind})
	}
	for _, a := range p.askSTUN(ctx) {
		add(a, msg.CandidateKindReflexive)
	}
	now := time.Now()
	p.mu.Lock()
	for a, at := range p.seen {
		if now.Sub(at) < seenFor {
			add(a, msg.CandidateKindObserved)
		}
	}
	p.mu.Unlock()
	for _, a := range p.locals() {
		add(netip.AddrPortFrom(a, port), msg.CandidateKindLocal)
	}
	return out, nil
}

func (p *PathConn) stunServers() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, l := range p.links {
		s := l.relay.STUN
		if s == "" && l.c != nil && l.c.Welcome().STUNPort != 0 {
			if u, err := url.Parse(l.url); err == nil {
				s = net.JoinHostPort(u.Hostname(), strconv.FormatUint(l.c.Welcome().STUNPort, 10))
			}
		}
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (p *PathConn) askSTUN(ctx context.Context) []netip.AddrPort {
	servers := p.stunServers()
	if len(servers) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, stunWait)
	defer cancel()
	var to []netip.AddrPort
	for _, s := range servers {
		to = append(to, resolveBoth(ctx, s)...)
	}
	if len(to) == 0 {
		return nil
	}
	answers := make(chan netip.AddrPort, len(to))
	ids := make([][txidLen]byte, len(to))
	p.mu.Lock()
	for i := range ids {
		_, _ = rand.Read(ids[i][:])
		p.stuns[ids[i]] = answers
	}
	udp := p.udp
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		for _, id := range ids {
			delete(p.stuns, id)
		}
		p.mu.Unlock()
	}()
	ask := func() {
		for i, a := range to {
			_, _ = udp.WriteToUDPAddrPort(relay.STUNRequest(ids[i]), a)
		}
	}
	ask()
	again := time.NewTimer(stunAgain)
	defer again.Stop()
	var out []netip.AddrPort
	for len(out) < len(to) {
		select {
		case a := <-answers:
			out = append(out, a)
		case <-again.C:
			ask()
		case <-ctx.Done():
			return out
		}
	}
	return out
}

func resolveBoth(ctx context.Context, server string) []netip.AddrPort {
	host, ps, err := net.SplitHostPort(server)
	if err != nil {
		return nil
	}
	port, err := strconv.ParseUint(ps, 10, 16)
	if err != nil {
		return nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil
	}
	var out []netip.AddrPort
	var v4, v6 bool
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.Is4() && !v4 || ip.Is6() && !v6 {
			v4, v6 = v4 || ip.Is4(), v6 || ip.Is6()
			out = append(out, netip.AddrPortFrom(ip, uint16(port)))
		}
	}
	return out
}
