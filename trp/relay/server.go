package relay

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/trp/transport"
)

// Limits are the limits a relay applies. A zero field takes its default.
type Limits struct {
	// BytesPerSecond and Burst size the token bucket of each node for the
	// packets it sends, over all its connections. Defaults 2 MB/s and 4 MB.
	BytesPerSecond int
	Burst          int
	// FramesPerSecond caps the frames the relay reads from one connection.
	// Past it, the relay reads the connection more slowly. Default 8000. A
	// node that is not in the allow list and gave no valid ticket gets 50, and
	// the relay ends its connection past that.
	FramesPerSecond int
	// MaxDestinations is the number of homed nodes one connection may hold
	// tickets for. Default 64.
	MaxDestinations int
	// TicketsPerMinute caps Ticket frames on one connection. Default 16.
	TicketsPerMinute int
	// ConnsPerIP caps the connections from one source address: one IPv4
	// address, or one IPv6 /56. Default 32.
	ConnsPerIP int
	// DialsPerMinute caps the new connections from one source address.
	// Default 120.
	DialsPerMinute int
	// ConnsPerNode caps the connections of one node that does not home.
	// Default 16.
	ConnsPerNode int
	// MaxConns caps all connections. Default 2048.
	MaxConns int
	// MaxPending caps the connections that did not prove a node key yet.
	// When all places are taken, the oldest one ends. Default 128.
	MaxPending int
	// MaxGuests caps the connections of nodes that are not in the allow list
	// and gave no valid ticket yet. When all places are taken, the oldest one
	// ends. Default 128.
	MaxGuests int
	// QueueLen is the number of frames queued to one receiver. A packet to a
	// full queue is dropped. Default 256.
	QueueLen int
	// QueueBytes caps the bytes queued to all receivers. Default 16 MiB. When
	// it is reached, the relay ends the receiver that has taken nothing for the
	// longest time, if that is a second or more.
	QueueBytes int
	// HelloTimeout is the time a new connection has to send a valid
	// RelayHello, and then the time a guest has to give a valid ticket.
	// Default 10 s.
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
	def(&l.FramesPerSecond, 8000)
	def(&l.MaxDestinations, 64)
	def(&l.TicketsPerMinute, 16)
	def(&l.ConnsPerIP, 32)
	def(&l.DialsPerMinute, 120)
	def(&l.ConnsPerNode, 16)
	def(&l.MaxConns, 2048)
	def(&l.MaxPending, 128)
	def(&l.MaxGuests, 128)
	def(&l.QueueLen, 256)
	def(&l.QueueBytes, 16<<20)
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
	// Allow reports whether a node is one of the machines of the relay. Such
	// a node may home, and it may send to any homed node without a ticket.
	// Nil allows no node.
	Allow func(transport.NodeID) bool
	// BehindProxy says that a reverse proxy ends TLS in front of the relay.
	// The relay then sends a challenge in place of the TLS exporter, and
	// takes the source address from the last X-Forwarded-For entry. Serve
	// then takes a plain listener.
	BehindProxy bool
	// ProxyNets are the networks the proxy connects from. The relay drops a
	// connection from any other address. Empty means the loopback.
	ProxyNets []netip.Prefix
	// STUNPort is the UDP port of the STUN server of the relay (ServeSTUN),
	// for the peers. Zero says that there is none.
	STUNPort int
	Limits   Limits
	// Logf logs one line. Nil logs nothing. The relay writes at most one line
	// a second after a burst of 60.
	Logf func(format string, args ...any)
	// LogAddrs puts the source addresses in the log lines.
	LogAddrs bool
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
}

// Stats counts what a relay did. Conns, Homes and QueuedBytes are current
// values, the rest are totals since the start.
type Stats struct {
	Conns           int64 `json:"conns"`
	Homes           int64 `json:"homes"`
	QueuedBytes     int64 `json:"queued_bytes"`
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
	conns, homes, queued, accepted, proofsRefused, homesRefused, homesReplaced atomic.Int64
	connsRefused, ticketsAccepted, ticketsRefused, packets, bytes              atomic.Int64
	droppedRate, droppedQueue, peerGone, protocolErrors                        atomic.Int64
}

type peerKey struct {
	node transport.NodeID
	lane uint64
}

type source struct {
	conns int
	dials bucket
}

type nodeState struct {
	conns  int
	bucket bucket
}

const maxSources = 4096

// Server is a relay. Serve runs it on a listener.
type Server struct {
	url    string
	path   string
	cfg    Config
	limits Limits
	now    func() time.Time
	c      counters

	mu      sync.Mutex
	homes   map[transport.NodeID]*conn
	peers   map[peerKey]*conn
	nodes   map[transport.NodeID]*nodeState
	conns   map[*conn]struct{}
	guests  []*conn
	sources map[string]*source
	pending []net.Conn
	placed  int
	lns     []net.Listener
	closing bool
	empty   chan struct{}

	logMu     sync.Mutex
	logBucket bucket
	logLost   int
}

// NewServer makes a relay for cfg.
func NewServer(cfg Config) (*Server, error) {
	u, err := NormalizeURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	s := &Server{
		url:     u,
		path:    u[strings.Index(u[len("https://"):], "/")+len("https://"):],
		cfg:     cfg,
		limits:  cfg.Limits.withDefaults(),
		now:     cfg.Now,
		homes:   map[transport.NodeID]*conn{},
		peers:   map[peerKey]*conn{},
		nodes:   map[transport.NodeID]*nodeState{},
		conns:   map[*conn]struct{}{},
		sources: map[string]*source{},
		empty:   make(chan struct{}),
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.logBucket = newBucket(1, 60, s.now())
	return s, nil
}

// URL is the normal form of the relay's public URL.
func (s *Server) URL() string { return s.url }

// Stats returns the counters.
func (s *Server) Stats() Stats {
	c := &s.c
	return Stats{
		Conns: c.conns.Load(), Homes: c.homes.Load(), QueuedBytes: c.queued.Load(), Accepted: c.accepted.Load(),
		ProofsRefused: c.proofsRefused.Load(), HomesRefused: c.homesRefused.Load(),
		HomesReplaced: c.homesReplaced.Load(), ConnsRefused: c.connsRefused.Load(),
		TicketsAccepted: c.ticketsAccepted.Load(), TicketsRefused: c.ticketsRefused.Load(),
		Packets: c.packets.Load(), Bytes: c.bytes.Load(), DroppedRate: c.droppedRate.Load(),
		DroppedQueue: c.droppedQueue.Load(), PeerGone: c.peerGone.Load(), ProtocolErrors: c.protocolErrors.Load(),
	}
}

func (s *Server) logf(ip, format string, args ...any) {
	if s.cfg.Logf == nil {
		return
	}
	s.logMu.Lock()
	ok := s.logBucket.take(1, s.now())
	lost := s.logLost
	if ok {
		s.logLost = 0
	} else {
		s.logLost++
	}
	s.logMu.Unlock()
	if !ok {
		return
	}
	if lost > 0 {
		s.cfg.Logf("relay: left out %d log lines", lost)
	}
	if ip != "" && s.cfg.LogAddrs {
		format += ", from " + ip
	}
	s.cfg.Logf("relay: "+format, args...)
}

func (s *Server) allowed(n transport.NodeID) bool { return s.cfg.Allow != nil && s.cfg.Allow(n) }

// Restart sends Restarting to every connection and closes them. The relay
// refuses new connections after it. Call it before the process stops.
func (s *Server) Restart(reconnectIn, tryFor time.Duration) {
	body := (&Restarting{ReconnectInMS: uint64(reconnectIn.Milliseconds()), TryForMS: uint64(tryFor.Milliseconds())}).Append(nil)
	s.mu.Lock()
	s.closing = true
	all := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		all = append(all, c)
	}
	s.mu.Unlock()
	for _, c := range all {
		c.sendFrame(TypeRestarting, body)
		c.closeAfterQueue(CloseShutdown, "relay stops")
	}
}

// Shutdown is Restart and Close. It then waits until every connection has sent
// what was queued, or until ctx ends.
func (s *Server) Shutdown(ctx context.Context, reconnectIn, tryFor time.Duration) {
	s.Restart(reconnectIn, tryFor)
	_ = s.Close()
	s.mu.Lock()
	none := len(s.conns) == 0
	s.mu.Unlock()
	if none {
		return
	}
	select {
	case <-s.empty:
	case <-ctx.Done():
	}
}

// Health sends a line of health text to every connection. An empty line
// clears it.
func (s *Server) Health(text string) {
	body := appendHealth(nil, text)
	s.mu.Lock()
	all := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		all = append(all, c)
	}
	s.mu.Unlock()
	for _, c := range all {
		c.sendFrame(TypeHealth, body)
	}
}

// Serve accepts peers on ln until Close. Give a TLS listener (TLS 1.3,
// HTTP/1.1), or a plain one when BehindProxy is set. An error of one accept,
// such as too many open files, does not end it.
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return net.ErrClosed
	}
	s.lns = append(s.lns, ln)
	s.mu.Unlock()
	var pause time.Duration
	for {
		nc, err := ln.Accept()
		if err != nil {
			s.mu.Lock()
			closing := s.closing
			s.mu.Unlock()
			if closing {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			pause = min(max(2*pause, 5*time.Millisecond), time.Second)
			s.logf("", "cannot take a connection: %v", err)
			<-time.After(pause)
			continue
		}
		pause = 0
		if !s.fromProxy(nc) {
			s.c.connsRefused.Add(1)
			_ = nc.Close()
			continue
		}
		_ = nc.SetDeadline(time.Now().Add(s.limits.HelloTimeout))
		s.enterPending(nc)
		go s.handle(nc)
	}
}

func (s *Server) fromProxy(nc net.Conn) bool {
	if !s.cfg.BehindProxy {
		return true
	}
	ap, err := netip.ParseAddrPort(nc.RemoteAddr().String())
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap()
	if len(s.cfg.ProxyNets) == 0 {
		return ip.IsLoopback()
	}
	return slices.ContainsFunc(s.cfg.ProxyNets, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// Close stops the listeners that Serve runs on. Call Restart first to tell
// the peers.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closing = true
	lns := s.lns
	s.lns = nil
	pending := s.pending
	s.pending = nil
	s.mu.Unlock()
	for _, ln := range lns {
		_ = ln.Close()
	}
	for _, nc := range pending {
		_ = nc.Close()
	}
	return nil
}

func (s *Server) enterPending(nc net.Conn) {
	s.mu.Lock()
	var oldest net.Conn
	if len(s.pending) >= s.limits.MaxPending {
		oldest = s.pending[0]
		s.pending = slices.Delete(s.pending, 0, 1)
	}
	s.pending = append(s.pending, nc)
	s.mu.Unlock()
	if oldest != nil {
		s.c.connsRefused.Add(1)
		_ = oldest.SetDeadline(time.Unix(1, 0))
	}
}

func (s *Server) leavePending(nc net.Conn) {
	s.mu.Lock()
	if i := slices.Index(s.pending, nc); i >= 0 {
		s.pending = slices.Delete(s.pending, i, i+1)
	}
	s.mu.Unlock()
}

const (
	maxRequest   = 8 << 10
	socketBuffer = 256 << 10
)

func reply(nc net.Conn, status, text string) {
	_, _ = io.WriteString(nc, "HTTP/1.1 "+status+"\r\nContent-Type: text/plain\r\nConnection: close\r\nContent-Length: "+strconv.Itoa(len(text)+1)+"\r\n\r\n"+text+"\n")
}

func sourceKey(addr string) string {
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		addr = ap.Addr().String()
	}
	ip, err := netip.ParseAddr(strings.Trim(addr, "[]"))
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is4() {
		return ip.String()
	}
	p, _ := ip.Prefix(56)
	return p.String()
}

func forwardedFor(h textproto.MIMEHeader) string {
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
	defer func() { _ = nc.Close() }()
	defer s.leavePending(nc)
	src := ""
	if !s.cfg.BehindProxy {
		src = sourceKey(nc.RemoteAddr().String())
		if !s.admit(src) {
			s.c.connsRefused.Add(1)
			return
		}
		defer s.release(src)
	}
	tc, _ := nc.(*tls.Conn)
	if tc != nil && tc.Handshake() != nil {
		return
	}
	limitBuffers(nc)
	lr := &io.LimitedReader{R: nc, N: maxRequest}
	br := bufio.NewReaderSize(lr, 1024)
	tp := textproto.NewReader(br)
	line, err := tp.ReadLine()
	if err != nil {
		return
	}
	h, err := tp.ReadMIMEHeader()
	if err != nil {
		return
	}
	lr.N = 1 << 62
	method, rest, _ := strings.Cut(line, " ")
	path, proto, _ := strings.Cut(rest, " ")
	if method != "GET" || !strings.HasPrefix(proto, "HTTP/1.") || !headerHas(h, "Upgrade", UpgradeProto) || !headerHas(h, "Connection", "upgrade") || path != s.path {
		reply(nc, "426 Upgrade Required", "This is a tuios relay. It takes only the tuios-relay/1 upgrade.")
		return
	}
	var binding []byte
	switch {
	case s.cfg.BehindProxy:
		src = sourceKey(forwardedFor(h))
		if !s.admit(src) {
			s.c.connsRefused.Add(1)
			reply(nc, "503 Service Unavailable", "The relay has too many connections.")
			return
		}
		defer s.release(src)
		binding = make([]byte, BindingLen)
		_, _ = rand.Read(binding)
	case tc != nil:
		cs := tc.ConnectionState()
		if binding, err = cs.ExportKeyingMaterial(ExporterLabel, nil, BindingLen); err != nil {
			return
		}
	default:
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
		return
	}
	s.serve(nc, br, src, binding)
}

func limitBuffers(nc net.Conn) {
	if tc, ok := nc.(*tls.Conn); ok {
		nc = tc.NetConn()
	}
	if c, ok := nc.(*net.TCPConn); ok {
		_ = c.SetReadBuffer(socketBuffer)
		_ = c.SetWriteBuffer(socketBuffer)
	}
}

func (s *Server) admit(src string) bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.placed >= s.limits.MaxConns+s.limits.MaxPending {
		return false
	}
	st := s.sources[src]
	if st == nil {
		if len(s.sources) >= maxSources {
			for k, o := range s.sources {
				if o.conns == 0 && o.dials.full(now) {
					delete(s.sources, k)
				}
			}
		}
		st = &source{dials: newBucket(s.limits.DialsPerMinute/60, s.limits.DialsPerMinute, now)}
		s.sources[src] = st
	}
	if st.conns >= s.limits.ConnsPerIP || !st.dials.take(1, now) {
		return false
	}
	st.conns++
	s.placed++
	return true
}

func (s *Server) release(src string) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.placed--
	st := s.sources[src]
	if st == nil {
		return
	}
	st.conns--
	if st.conns <= 0 && (st.dials.full(now) || len(s.sources) > maxSources) {
		delete(s.sources, src)
	}
}

type bucket struct {
	rate, burst float64
	tokens      float64
	last        time.Time
}

func newBucket(rate, burst int, now time.Time) bucket {
	return bucket{rate: float64(max(rate, 1)), burst: float64(burst), tokens: float64(burst), last: now}
}

func (b *bucket) fill(now time.Time) {
	if d := now.Sub(b.last); d > 0 {
		b.tokens = min(b.burst, b.tokens+d.Seconds()*b.rate)
		b.last = now
	}
}

func (b *bucket) full(now time.Time) bool {
	b.fill(now)
	return b.tokens >= b.burst
}

func (b *bucket) take(n int, now time.Time) bool {
	b.fill(now)
	if b.tokens < float64(n) {
		return false
	}
	b.tokens -= float64(n)
	return true
}

func (b *bucket) wait(n int, now time.Time) time.Duration {
	b.fill(now)
	b.tokens -= float64(n)
	if b.tokens >= 0 {
		return 0
	}
	return time.Duration(-b.tokens / b.rate * float64(time.Second))
}
