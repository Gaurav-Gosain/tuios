package relay

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// Limits are the limits a relay applies. A zero field takes its default.
type Limits struct {
	// BytesPerSecond and Burst size the token bucket of each connection for
	// the packets it sends. Defaults 2 MB/s and 4 MB.
	BytesPerSecond int
	Burst          int
	// MaxDestinations is the number of homed nodes one connection may hold
	// tickets for. Default 64.
	MaxDestinations int
	// TicketsPerMinute caps Ticket frames on one connection. Default 16.
	TicketsPerMinute int
	// ConnsPerIP caps the connections from one source address. Default 32.
	ConnsPerIP int
	// MaxConns caps all connections. Default 4096.
	MaxConns int
	// QueueLen is the number of frames queued to one receiver. A packet to a
	// full queue is dropped. Default 256.
	QueueLen int
	// HelloTimeout is the time a new connection has to send a valid
	// RelayHello. Default 10 s.
	HelloTimeout time.Duration
	// Keepalive is the Ping interval. A connection with no frame for two
	// intervals is closed. Default 30 s.
	Keepalive time.Duration
}

func (l Limits) withDefaults() Limits {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&l.BytesPerSecond, 2_000_000)
	def(&l.Burst, 4_000_000)
	def(&l.MaxDestinations, 64)
	def(&l.TicketsPerMinute, 16)
	def(&l.ConnsPerIP, 32)
	def(&l.MaxConns, 4096)
	def(&l.QueueLen, 256)
	if l.HelloTimeout <= 0 {
		l.HelloTimeout = 10 * time.Second
	}
	if l.Keepalive <= 0 {
		l.Keepalive = 30 * time.Second
	}
	return l
}

// Config configures a relay Server.
type Config struct {
	// URL is the public URL of the relay. Proofs sign it, so it must be the
	// URL that peers dial.
	URL string
	// Allow reports whether a node may home on the relay. Nil allows no
	// node.
	Allow func(transport.NodeID) bool
	// BehindProxy says that a reverse proxy ends TLS in front of the relay.
	// The relay then sends a challenge in place of the TLS exporter, and
	// takes the source address from the last X-Forwarded-For entry. Serve
	// then takes a plain listener.
	BehindProxy bool
	Limits      Limits
	// Logf logs one line. Nil logs nothing.
	Logf func(format string, args ...any)
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
}

// Stats counts what a relay did. Conns and Homes are current values, the
// rest are totals since the start.
type Stats struct {
	Conns           int64 `json:"conns"`
	Homes           int64 `json:"homes"`
	Accepted        int64 `json:"accepted"`
	ProofsRefused   int64 `json:"proofs_refused"`
	HomesRefused    int64 `json:"homes_refused"`
	HomesReplaced   int64 `json:"homes_replaced"`
	ConnsRefused    int64 `json:"conns_refused"`
	TicketsAccepted int64 `json:"tickets_accepted"`
	TicketsRefused  int64 `json:"tickets_refused"`
	Packets         int64 `json:"packets"`
	Bytes           int64 `json:"bytes"`
	DroppedRate     int64 `json:"dropped_rate"`
	DroppedQueue    int64 `json:"dropped_queue"`
	PeerGone        int64 `json:"peer_gone"`
	ProtocolErrors  int64 `json:"protocol_errors"`
}

type counters struct {
	conns, homes, accepted, proofsRefused, homesRefused, homesReplaced, connsRefused atomic.Int64
	ticketsAccepted, ticketsRefused, packets, bytes, droppedRate, droppedQueue       atomic.Int64
	peerGone, protocolErrors                                                         atomic.Int64
}

// Server is a relay. Serve runs it on a listener.
type Server struct {
	url    string
	cfg    Config
	limits Limits
	now    func() time.Time
	c      counters

	mu       sync.Mutex
	homes    map[transport.NodeID]*conn
	peers    map[transport.NodeID]*conn
	path     string
	lns      []net.Listener
	perIP    map[string]int
	admitted int
	conns    map[*conn]struct{}
	closing  bool
}

// NewServer makes a relay for cfg.
func NewServer(cfg Config) (*Server, error) {
	u, err := NormalizeURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	s := &Server{
		url:    u,
		path:   u[strings.Index(u[len("https://"):], "/")+len("https://"):],
		cfg:    cfg,
		limits: cfg.Limits.withDefaults(),
		now:    cfg.Now,
		homes:  map[transport.NodeID]*conn{},
		peers:  map[transport.NodeID]*conn{},
		perIP:  map[string]int{},
		conns:  map[*conn]struct{}{},
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

// URL is the normal form of the relay's public URL.
func (s *Server) URL() string { return s.url }

// Stats returns the counters.
func (s *Server) Stats() Stats {
	c := &s.c
	return Stats{
		Conns: c.conns.Load(), Homes: c.homes.Load(), Accepted: c.accepted.Load(),
		ProofsRefused: c.proofsRefused.Load(), HomesRefused: c.homesRefused.Load(),
		HomesReplaced: c.homesReplaced.Load(), ConnsRefused: c.connsRefused.Load(),
		TicketsAccepted: c.ticketsAccepted.Load(), TicketsRefused: c.ticketsRefused.Load(),
		Packets: c.packets.Load(), Bytes: c.bytes.Load(), DroppedRate: c.droppedRate.Load(),
		DroppedQueue: c.droppedQueue.Load(), PeerGone: c.peerGone.Load(), ProtocolErrors: c.protocolErrors.Load(),
	}
}

func (s *Server) logf(format string, args ...any) {
	if s.cfg.Logf != nil {
		s.cfg.Logf(format, args...)
	}
}

// Restart sends Restarting to every connection and closes them. The relay
// refuses new connections after it. Call it before the process stops.
func (s *Server) Restart(reconnectIn, tryFor time.Duration) {
	body := (&Restarting{ReconnectInMS: uint64(reconnectIn.Milliseconds()), TryForMS: uint64(tryFor.Milliseconds())}).Append(nil)
	f := encodeFrame(TypeRestarting, body)
	s.mu.Lock()
	s.closing = true
	all := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		all = append(all, c)
	}
	s.mu.Unlock()
	for _, c := range all {
		c.enqueueControl(f)
		c.closeAfterQueue(CloseShutdown, "relay stops")
	}
}

// Health sends a line of health text to every connection. An empty line
// clears it.
func (s *Server) Health(text string) {
	f := encodeFrame(TypeHealth, appendHealth(nil, text))
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		c.enqueue(f)
	}
}

// Serve accepts peers on ln until Close. Give a TLS listener (TLS 1.3,
// HTTP/1.1), or a plain one when BehindProxy is set.
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return net.ErrClosed
	}
	s.lns = append(s.lns, ln)
	s.mu.Unlock()
	for {
		nc, err := ln.Accept()
		if err != nil {
			s.mu.Lock()
			closing := s.closing
			s.mu.Unlock()
			if closing {
				return nil
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return err
		}
		go s.handle(nc)
	}
}

// Close stops the listeners that Serve runs on. Call Restart first to tell
// the peers.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closing = true
	lns := s.lns
	s.lns = nil
	s.mu.Unlock()
	for _, ln := range lns {
		_ = ln.Close()
	}
	return nil
}

const maxRequest = 8 << 10

func reply(nc net.Conn, status, text string) {
	_, _ = io.WriteString(nc, "HTTP/1.1 "+status+"\r\nContent-Type: text/plain\r\nConnection: close\r\nContent-Length: "+strconv.Itoa(len(text)+1)+"\r\n\r\n"+text+"\n")
	_ = nc.Close()
}

func remoteIP(nc net.Conn) string {
	host, _, err := net.SplitHostPort(nc.RemoteAddr().String())
	if err != nil {
		return nc.RemoteAddr().String()
	}
	return host
}

func forwardedIP(h textproto.MIMEHeader) string {
	xff := h.Values("X-Forwarded-For")
	if len(xff) == 0 {
		return ""
	}
	last := xff[len(xff)-1]
	if i := strings.LastIndexByte(last, ','); i >= 0 {
		last = last[i+1:]
	}
	return strings.TrimSpace(last)
}

func headerHas(h textproto.MIMEHeader, name, token string) bool {
	for _, v := range h.Values(name) {
		for p := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(p), token) {
				return true
			}
		}
	}
	return false
}

func (s *Server) handle(nc net.Conn) {
	ip := remoteIP(nc)
	if !s.cfg.BehindProxy && !s.admit(ip) {
		s.c.connsRefused.Add(1)
		_ = nc.Close()
		return
	}
	_ = nc.SetDeadline(s.now().Add(s.limits.HelloTimeout))
	var binding []byte
	if tc, ok := nc.(*tls.Conn); ok {
		if err := tc.Handshake(); err != nil {
			s.release(ip)
			_ = nc.Close()
			return
		}
		cs := tc.ConnectionState()
		ekm, err := cs.ExportKeyingMaterial(ExporterLabel, nil, BindingLen)
		if err != nil {
			s.release(ip)
			_ = nc.Close()
			return
		}
		binding = ekm
	}
	lr := &io.LimitedReader{R: nc, N: maxRequest}
	br := bufio.NewReader(lr)
	tp := textproto.NewReader(br)
	line, err := tp.ReadLine()
	var h textproto.MIMEHeader
	if err == nil {
		h, err = tp.ReadMIMEHeader()
	}
	if !s.cfg.BehindProxy && err != nil {
		s.release(ip)
		_ = nc.Close()
		return
	}
	if err != nil {
		_ = nc.Close()
		return
	}
	lr.N = 1 << 62
	method, rest, _ := strings.Cut(line, " ")
	path, proto, _ := strings.Cut(rest, " ")
	if method != "GET" || !strings.HasPrefix(proto, "HTTP/1.") || !headerHas(h, "Upgrade", UpgradeProto) || !headerHas(h, "Connection", "upgrade") || path != s.path {
		if !s.cfg.BehindProxy {
			s.release(ip)
		}
		reply(nc, "426 Upgrade Required", "This is a tuios relay. It takes only the tuios-relay/1 upgrade.")
		return
	}
	if s.cfg.BehindProxy {
		if f := forwardedIP(h); f != "" {
			ip = f
		}
		if !s.admit(ip) {
			s.c.connsRefused.Add(1)
			reply(nc, "503 Service Unavailable", "The relay has too many connections.")
			return
		}
		binding = make([]byte, BindingLen)
		_, _ = rand.Read(binding)
	}
	if binding == nil {
		s.release(ip)
		reply(nc, "400 Bad Request", "The relay needs TLS.")
		return
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + UpgradeProto + "\r\n"
	if s.cfg.BehindProxy {
		resp += AuthHeader + ": challenge\r\n\r\n" + string(encodeFrame(TypePing, appendPing(nil, binding)))
	} else {
		resp += "\r\n"
	}
	if _, err := io.WriteString(nc, resp); err != nil {
		_ = nc.Close()
		s.release(ip)
		return
	}
	s.serve(nc, br, ip, binding)
}

func (s *Server) admit(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.admitted >= s.limits.MaxConns || s.perIP[ip] >= s.limits.ConnsPerIP {
		return false
	}
	s.perIP[ip]++
	s.admitted++
	return true
}

func (s *Server) release(ip string) {
	s.mu.Lock()
	if s.perIP[ip]--; s.perIP[ip] <= 0 {
		delete(s.perIP, ip)
	}
	s.admitted--
	s.mu.Unlock()
}

type conn struct {
	s      *Server
	nc     net.Conn
	ip     string
	node   transport.NodeID
	home   bool
	queue  chan []byte
	done   chan struct{}
	once   sync.Once
	closeF atomic.Pointer[[]byte]

	tickets map[transport.NodeID]time.Time

	bucket      bucket
	ticketTimes []time.Time
	goneSent    map[transport.NodeID]time.Time
}

func (s *Server) serve(nc net.Conn, br *bufio.Reader, ip string, binding []byte) {
	defer s.release(ip)
	r := frame.NewReader(br)
	r.SetMaxSize(MaxFrame)
	f, err := r.Next()
	if err != nil || f.Type != TypeHello {
		if err == nil {
			s.c.protocolErrors.Add(1)
		}
		_ = nc.Close()
		return
	}
	var h Hello
	if h.Decode(f.Body) != nil {
		s.c.protocolErrors.Add(1)
		_ = nc.Close()
		return
	}
	if !VerifyProof(h.Node, h.Sig, s.url, binding) {
		s.c.proofsRefused.Add(1)
		s.logf("relay: refused a proof from %s", ip)
		_ = nc.Close()
		return
	}
	if h.Home && (s.cfg.Allow == nil || !s.cfg.Allow(h.Node)) {
		s.c.homesRefused.Add(1)
		s.logf("relay: refused a home for %s from %s: the node is not in the allow list", h.Node, ip)
		_, _ = nc.Write(encodeFrame(TypeClose, (&Close{Code: CloseHomeRefused, Reason: "home refused"}).Append(nil)))
		_ = nc.Close()
		return
	}
	c := &conn{
		s: s, nc: nc, ip: ip, node: h.Node, home: h.Home,
		queue:    make(chan []byte, s.limits.QueueLen),
		done:     make(chan struct{}),
		tickets:  map[transport.NodeID]time.Time{},
		goneSent: map[transport.NodeID]time.Time{},
		bucket:   newBucket(s.limits.BytesPerSecond, s.limits.Burst, s.now()),
	}
	if !s.register(c) {
		_ = nc.Close()
		return
	}
	defer s.unregister(c)
	w := Welcome{
		MaxPacket:      MaxPacket,
		BytesPerSecond: uint64(s.limits.BytesPerSecond),
		Burst:          uint64(s.limits.Burst),
		KeepaliveMS:    uint64(s.limits.Keepalive.Milliseconds()),
	}
	if _, err := nc.Write(encodeFrame(TypeWelcome, w.Append(nil))); err != nil {
		_ = nc.Close()
		return
	}
	_ = nc.SetDeadline(time.Time{})
	go c.writeLoop()
	c.readLoop(r)
}

func (s *Server) register(c *conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.conns[c] = struct{}{}
	s.c.conns.Add(1)
	s.c.accepted.Add(1)
	if c.home {
		if old := s.homes[c.node]; old != nil {
			s.c.homesReplaced.Add(1)
			old.closeAfterQueue(CloseReplaced, "a newer home for this node")
		} else {
			s.c.homes.Add(1)
		}
		s.homes[c.node] = c
		s.logf("relay: home %s from %s", c.node, c.ip)
	} else {
		s.peers[c.node] = c
		s.logf("relay: peer %s from %s", c.node, c.ip)
	}
	return true
}

func (s *Server) unregister(c *conn) {
	if c.closeF.Load() != nil {
		t := time.NewTimer(time.Second)
		select {
		case <-c.done:
		case <-t.C:
		}
		t.Stop()
	}
	c.shut()
	s.mu.Lock()
	delete(s.conns, c)
	s.c.conns.Add(-1)
	var notify []*conn
	if c.home && s.homes[c.node] == c {
		delete(s.homes, c.node)
		s.c.homes.Add(-1)
		for o := range s.conns {
			if _, ok := o.tickets[c.node]; ok {
				notify = append(notify, o)
			}
		}
	}
	if s.peers[c.node] == c {
		delete(s.peers, c.node)
	}
	s.mu.Unlock()
	if len(notify) > 0 {
		f := encodeFrame(TypePeerGone, (&PeerGone{Node: c.node, Reason: GoneLeft}).Append(nil))
		for _, o := range notify {
			o.enqueueControl(f)
		}
	}
	s.logf("relay: %s left", c.node)
}

func (c *conn) shut() {
	c.once.Do(func() {
		close(c.done)
		_ = c.nc.Close()
	})
}

func (c *conn) closeAfterQueue(code uint32, reason string) {
	f := encodeFrame(TypeClose, (&Close{Code: code, Reason: reason}).Append(nil))
	if !c.closeF.CompareAndSwap(nil, &f) {
		return
	}
	select {
	case c.queue <- nil:
	default:
		c.shut()
	}
}

func (c *conn) enqueue(f []byte) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.queue <- f:
		return true
	default:
		return false
	}
}

func (c *conn) enqueueControl(f []byte) {
	t := time.NewTimer(time.Second)
	defer t.Stop()
	select {
	case c.queue <- f:
	case <-c.done:
	case <-t.C:
	}
}

func (c *conn) writeLoop() {
	bw := bufio.NewWriterSize(c.nc, 16<<10)
	ping := time.NewTicker(c.s.limits.Keepalive)
	defer ping.Stop()
	var seq uint64
	write := func(f []byte) bool {
		_ = c.nc.SetWriteDeadline(time.Now().Add(c.s.limits.Keepalive))
		_, err := bw.Write(f)
		return err == nil
	}
	for {
		select {
		case <-c.done:
			return
		case <-ping.C:
			seq++
			var d [8]byte
			for i := range d {
				d[i] = byte(seq >> (8 * i))
			}
			if !write(encodeFrame(TypePing, appendPing(nil, d[:]))) || bw.Flush() != nil {
				c.shut()
				return
			}
		case f := <-c.queue:
			if f == nil {
				if p := c.closeF.Load(); p != nil {
					_ = write(*p)
				}
				_ = bw.Flush()
				c.shut()
				return
			}
			if !write(f) {
				c.shut()
				return
			}
			for more := true; more; {
				select {
				case f = <-c.queue:
					if f == nil {
						if p := c.closeF.Load(); p != nil {
							_ = write(*p)
						}
						_ = bw.Flush()
						c.shut()
						return
					}
					if !write(f) {
						c.shut()
						return
					}
				default:
					more = false
				}
			}
			if bw.Flush() != nil {
				c.shut()
				return
			}
		}
	}
}

func (c *conn) readLoop(r *frame.Reader) {
	s := c.s
	for {
		_ = c.nc.SetReadDeadline(time.Now().Add(2 * s.limits.Keepalive))
		f, err := r.Next()
		if err != nil {
			select {
			case <-c.done:
			default:
				if ne, ok := err.(net.Error); ok && ne.Timeout() {
					c.closeAfterQueue(CloseIdle, "no frame for two keepalive intervals")
				} else if err == frame.ErrTooLarge || err == frame.ErrVarint {
					s.c.protocolErrors.Add(1)
				}
			}
			return
		}
		switch f.Type {
		case TypeSend:
			var p Packet
			if p.Decode(f.Body) != nil {
				c.protocolError()
				return
			}
			c.send(p)
		case TypeTicket:
			t, err := decodeTicketFrame(f.Body)
			if err != nil {
				c.protocolError()
				return
			}
			c.ticket(t)
		case TypePing:
			data, err := decodePing(f.Body)
			if err != nil {
				c.protocolError()
				return
			}
			c.enqueue(encodeFrame(TypePong, appendPing(nil, data)))
		case TypePong:
		case TypeClose:
			return
		case TypeHello, TypeWelcome, TypeRecv, TypePeerGone, TypeHealth, TypeRestarting:
			c.protocolError()
			return
		}
	}
}

func (c *conn) protocolError() {
	c.s.c.protocolErrors.Add(1)
	c.closeAfterQueue(CloseProtocol, "protocol error")
}

func (c *conn) gone(node transport.NodeID, why GoneReason, always bool) {
	now := c.s.now()
	if last, ok := c.goneSent[node]; ok && !always && now.Sub(last) < time.Second {
		return
	}
	if len(c.goneSent) >= 2*c.s.limits.MaxDestinations {
		clear(c.goneSent)
	}
	c.goneSent[node] = now
	c.s.c.peerGone.Add(1)
	c.enqueue(encodeFrame(TypePeerGone, (&PeerGone{Node: node, Reason: why}).Append(nil)))
}

func (c *conn) ticket(b []byte) {
	s := c.s
	now := s.now()
	keep := c.ticketTimes[:0]
	for _, t := range c.ticketTimes {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	c.ticketTimes = keep
	t, err := ParseTicket(b)
	if err != nil {
		s.c.ticketsRefused.Add(1)
		return
	}
	if len(c.ticketTimes) >= s.limits.TicketsPerMinute {
		s.c.ticketsRefused.Add(1)
		c.gone(t.Issuer, GoneTicketRefused, true)
		return
	}
	c.ticketTimes = append(c.ticketTimes, now)
	err = t.Verify(c.node, now)
	if err == nil {
		s.mu.Lock()
		_, homed := s.homes[t.Issuer]
		s.mu.Unlock()
		if !homed && (s.cfg.Allow == nil || !s.cfg.Allow(t.Issuer)) {
			err = ErrTicketIssuer
		}
	}
	if err == nil {
		s.mu.Lock()
		if _, ok := c.tickets[t.Issuer]; !ok && len(c.tickets) >= s.limits.MaxDestinations {
			for n, exp := range c.tickets {
				if !now.Before(exp) {
					delete(c.tickets, n)
				}
			}
			if len(c.tickets) >= s.limits.MaxDestinations {
				err = ErrTicketIssuer
			}
		}
		if err == nil {
			c.tickets[t.Issuer] = t.Expiry
		}
		s.mu.Unlock()
	}
	if err != nil {
		s.c.ticketsRefused.Add(1)
		s.logf("relay: refused a ticket from %s for %s: %v", c.node, t.Issuer, err)
		c.gone(t.Issuer, GoneTicketRefused, true)
		return
	}
	s.c.ticketsAccepted.Add(1)
	delete(c.goneSent, t.Issuer)
}

func (c *conn) send(p Packet) {
	s := c.s
	now := s.now()
	if !c.bucket.take(len(p.Packet), now) {
		s.c.droppedRate.Add(1)
		return
	}
	s.mu.Lock()
	dst, homed := s.homes[p.Peer], true
	if dst == nil {
		dst, homed = s.peers[p.Peer], false
	}
	ok := false
	if dst != nil {
		if homed {
			exp, has := c.tickets[p.Peer]
			ok = has && now.Before(exp)
		}
		if !ok {
			exp, has := dst.tickets[c.node]
			ok = has && now.Before(exp)
		}
	}
	s.mu.Unlock()
	switch {
	case dst == nil:
		c.gone(p.Peer, GoneNotHomed, false)
		return
	case !ok && homed:
		c.gone(p.Peer, GoneTicketRefused, false)
		return
	case !ok:
		c.gone(p.Peer, GoneNotHomed, false)
		return
	}
	if !dst.enqueue(encodeFrame(TypeRecv, (&Packet{Peer: c.node, Packet: p.Packet}).Append(nil))) {
		s.c.droppedQueue.Add(1)
		return
	}
	s.c.packets.Add(1)
	s.c.bytes.Add(int64(len(p.Packet)))
}

type bucket struct {
	rate, burst float64
	tokens      float64
	last        time.Time
}

func newBucket(rate, burst int, now time.Time) bucket {
	return bucket{rate: float64(rate), burst: float64(burst), tokens: float64(burst), last: now}
}

func (b *bucket) take(n int, now time.Time) bool {
	if d := now.Sub(b.last); d > 0 {
		b.tokens = min(b.burst, b.tokens+d.Seconds()*b.rate)
		b.last = now
	}
	if b.tokens < float64(n) {
		return false
	}
	b.tokens -= float64(n)
	return true
}
