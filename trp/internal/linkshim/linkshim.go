// Package linkshim emulates a bad network link inside one process, for tests
// and benchmarks that need loss, delay and a rate limit without root or
// netem.
//
// A Shim listens on one port for UDP and for TCP, like a TRP server, and
// relays both to a target. UDP packets see random loss, a rate limit with a
// drop-tail queue, and a fixed one-way delay, per direction, so QUIC sees
// real loss. TCP bytes see the delay and the rate limit. A full queue holds
// the TCP sender back instead of a drop: the kernel's TCP would hide any loss
// from user space.
package linkshim

import (
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Profile describes one direction of the link.
type Profile struct {
	// Delay is the one-way delay.
	Delay time.Duration
	// Loss is the chance, 0 to 1, that a UDP packet is dropped.
	Loss float64
	// Rate is the bottleneck in bits per second. Zero means no limit.
	Rate float64
	// Queue is how much backlog, in time at Rate, the bottleneck holds before
	// it drops. Zero means 50 ms.
	Queue time.Duration
	// Jitter is the most extra delay a UDP packet gets, drawn evenly from
	// zero to Jitter. Packets stay in order.
	Jitter time.Duration
}

// WaitBuckets is the length of a wait histogram in Stats.
const WaitBuckets = 64

// Stats counts what the shim did. UpWait and DownWait count packets by how
// many whole milliseconds they waited at the bottleneck before it sent them;
// the last bucket also holds every longer wait. The bottleneck runs on its
// own schedule, so a busy CPU does not change these waits.
type Stats struct {
	UpPackets, DownPackets atomic.Int64
	UpDrops, DownDrops     atomic.Int64
	UpBytes, DownBytes     atomic.Int64
	UpWait, DownWait       [WaitBuckets]atomic.Int64
}

// Shim is a running relay.
type Shim struct {
	target string
	up     Profile
	down   Profile
	rng    *rand.Rand
	rngMu  sync.Mutex

	udp *net.UDPConn
	tcp net.Listener

	dialErr  atomic.Pointer[error]
	blockUDP atomic.Bool
	blockAll atomic.Bool

	mu       sync.Mutex
	flows    map[string]*udpFlow
	tcpConns map[net.Conn]struct{}

	Stats Stats

	done chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

// New starts a shim on a free port of 127.0.0.1 that relays to target. Up is
// the client to server direction. The seed makes loss repeatable.
func New(target string, up, down Profile, seed uint64) (*Shim, error) {
	s := &Shim{
		target:   target,
		up:       up,
		down:     down,
		rng:      rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		flows:    map[string]*udpFlow{},
		tcpConns: map[net.Conn]struct{}{},
		done:     make(chan struct{}),
	}
	var err error
	for range 20 {
		s.udp, err = net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return nil, err
		}
		port := s.udp.LocalAddr().(*net.UDPAddr).Port
		s.tcp, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			break
		}
		_ = s.udp.Close()
	}
	if err != nil {
		return nil, err
	}
	s.wg.Go(s.serveUDP)
	s.wg.Go(s.serveTCP)
	return s, nil
}

// Addr is the host:port clients dial.
func (s *Shim) Addr() string { return s.tcp.Addr().String() }

// DialError is the last error the shim got when it opened a TCP connection to
// the target. The client sees only a closed connection.
func (s *Shim) DialError() error {
	if err := s.dialErr.Load(); err != nil {
		return *err
	}
	return nil
}

// BlockUDP drops every UDP packet in both directions while on, as a network
// that blocks UDP does.
func (s *Shim) BlockUDP(on bool) { s.blockUDP.Store(on) }

// Outage drops every UDP packet and stalls every TCP byte while on, as a
// lost link does.
func (s *Shim) Outage(on bool) { s.blockAll.Store(on) }

// Shape changes both directions of the link from now on, as a path that gets
// slower or moves to another route does. Open flows keep their backlog.
func (s *Shim) Shape(up, down Profile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.up, s.down = up, down
	for _, f := range s.flows {
		f.upPipe.shape(up)
		f.dnPipe.shape(down)
	}
}

// CutTCP closes every relayed TCP connection, as a NAT that forgot them.
func (s *Shim) CutTCP() {
	s.mu.Lock()
	for c := range s.tcpConns {
		_ = c.Close()
	}
	s.mu.Unlock()
}

// Close stops the shim.
func (s *Shim) Close() error {
	s.once.Do(func() {
		close(s.done)
		_ = s.udp.Close()
		_ = s.tcp.Close()
		s.mu.Lock()
		for _, f := range s.flows {
			_ = f.up.Close()
		}
		for c := range s.tcpConns {
			_ = c.Close()
		}
		s.mu.Unlock()
	})
	s.wg.Wait()
	return nil
}

func (s *Shim) lose(p float64) bool {
	if p <= 0 {
		return false
	}
	s.rngMu.Lock()
	defer s.rngMu.Unlock()
	return s.rng.Float64() < p
}

type pipe struct {
	prof  Profile
	wait  *[WaitBuckets]atomic.Int64
	drops *atomic.Int64
	count *atomic.Int64
	bytes *atomic.Int64
	send  func([]byte)

	mu   sync.Mutex
	free time.Time
	last time.Time
	q    []queued
	wake chan struct{}
}

type queued struct {
	at time.Time
	b  []byte
}

func newPipe(p Profile, wait *[WaitBuckets]atomic.Int64, drops, count, bytes *atomic.Int64, send func([]byte), done <-chan struct{}, wg *sync.WaitGroup) *pipe {
	if p.Queue == 0 {
		p.Queue = 50 * time.Millisecond
	}
	pp := &pipe{prof: p, wait: wait, drops: drops, count: count, bytes: bytes, send: send, wake: make(chan struct{}, 1)}
	wg.Go(func() { pp.run(done) })
	return pp
}

func (p *pipe) loss() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.prof.Loss
}

func (p *pipe) shape(prof Profile) {
	if prof.Queue == 0 {
		prof.Queue = 50 * time.Millisecond
	}
	p.mu.Lock()
	p.prof = prof
	p.mu.Unlock()
}

func (p *pipe) push(b []byte) {
	now := time.Now()
	p.mu.Lock()
	depart := now
	if p.prof.Rate > 0 {
		if p.free.After(now) {
			depart = p.free
		}
		if depart.Sub(now) > p.prof.Queue {
			p.mu.Unlock()
			p.drops.Add(1)
			return
		}
		p.wait[min(int(depart.Sub(now)/time.Millisecond), WaitBuckets-1)].Add(1)
		depart = depart.Add(time.Duration(float64(len(b)*8) / p.prof.Rate * float64(time.Second)))
		p.free = depart
	}
	at := depart.Add(p.prof.Delay)
	if p.prof.Jitter > 0 {
		at = at.Add(rand.N(p.prof.Jitter))
	}
	if at.Before(p.last) {
		at = p.last
	}
	p.last = at
	p.q = append(p.q, queued{at: at, b: b})
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *pipe) run(done <-chan struct{}) {
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	for {
		p.mu.Lock()
		var next time.Time
		var out [][]byte
		now := time.Now()
		for len(p.q) > 0 && !p.q[0].at.After(now) {
			out = append(out, p.q[0].b)
			p.q = p.q[1:]
		}
		if len(p.q) > 0 {
			next = p.q[0].at
		}
		p.mu.Unlock()
		for _, b := range out {
			p.count.Add(1)
			p.bytes.Add(int64(len(b)))
			p.send(b)
		}
		wait := time.Hour
		if !next.IsZero() {
			wait = time.Until(next)
		}
		t.Reset(wait)
		select {
		case <-done:
			return
		case <-p.wake:
		case <-t.C:
		}
	}
}

type udpFlow struct {
	client *net.UDPAddr
	up     *net.UDPConn
	upPipe *pipe
	dnPipe *pipe
}

func (s *Shim) serveUDP() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := s.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if s.blockUDP.Load() || s.blockAll.Load() {
			s.Stats.UpDrops.Add(1)
			continue
		}
		f, err := s.flow(from)
		if err != nil {
			continue
		}
		if s.lose(f.upPipe.loss()) {
			s.Stats.UpDrops.Add(1)
			continue
		}
		f.upPipe.push(append([]byte(nil), buf[:n]...))
	}
}

func (s *Shim) flow(from *net.UDPAddr) (*udpFlow, error) {
	key := from.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.flows[key]; f != nil {
		return f, nil
	}
	raddr, err := net.ResolveUDPAddr("udp", s.target)
	if err != nil {
		return nil, err
	}
	up, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}
	f := &udpFlow{client: from, up: up}
	f.upPipe = newPipe(s.up, &s.Stats.UpWait, &s.Stats.UpDrops, &s.Stats.UpPackets, &s.Stats.UpBytes, func(b []byte) { _, _ = up.Write(b) }, s.done, &s.wg)
	f.dnPipe = newPipe(s.down, &s.Stats.DownWait, &s.Stats.DownDrops, &s.Stats.DownPackets, &s.Stats.DownBytes, func(b []byte) { _, _ = s.udp.WriteToUDP(b, from) }, s.done, &s.wg)
	s.flows[key] = f
	s.wg.Go(func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := up.Read(buf)
			if err != nil {
				return
			}
			if s.blockUDP.Load() || s.blockAll.Load() || s.lose(f.dnPipe.loss()) {
				s.Stats.DownDrops.Add(1)
				continue
			}
			f.dnPipe.push(append([]byte(nil), buf[:n]...))
		}
	})
	return f, nil
}

func (s *Shim) serveTCP() {
	for {
		c, err := s.tcp.Accept()
		if err != nil {
			return
		}
		u, err := net.Dial("tcp", s.target)
		if err != nil {
			s.dialErr.Store(&err)
			_ = c.Close()
			continue
		}
		s.mu.Lock()
		s.tcpConns[c] = struct{}{}
		s.tcpConns[u] = struct{}{}
		s.mu.Unlock()
		s.wg.Go(func() { s.relayTCP(c, u, s.up, &s.Stats.UpWait, &s.Stats.UpBytes) })
		s.wg.Go(func() { s.relayTCP(u, c, s.down, &s.Stats.DownWait, &s.Stats.DownBytes) })
	}
}

func (s *Shim) relayTCP(src, dst net.Conn, prof Profile, wait *[WaitBuckets]atomic.Int64, bytes *atomic.Int64) {
	type chunk struct {
		at time.Time
		b  []byte
	}
	ch := make(chan chunk, 4096)
	var wg sync.WaitGroup
	wg.Go(func() {
		defer func() {
			_ = dst.Close()
			_ = src.Close()
		}()
		for c := range ch {
			if d := time.Until(c.at); d > 0 {
				time.Sleep(d)
			}
			for s.blockAll.Load() {
				select {
				case <-s.done:
					return
				case <-time.After(5 * time.Millisecond):
				}
			}
			if _, err := dst.Write(c.b); err != nil {
				return
			}
			bytes.Add(int64(len(c.b)))
		}
	})
	if prof.Queue == 0 {
		prof.Queue = 50 * time.Millisecond
	}
	buf := make([]byte, 32<<10)
	if prof.Rate > 0 {
		buf = buf[:4<<10]
	}
	var free time.Time
	for {
		n, err := src.Read(buf)
		if n > 0 {
			depart := time.Now()
			if prof.Rate > 0 {
				if backlog := free.Sub(depart); backlog > prof.Queue {
					time.Sleep(backlog - prof.Queue)
					depart = time.Now()
				}
				now := depart
				if free.After(depart) {
					depart = free
				}
				wait[min(int(depart.Sub(now)/time.Millisecond), WaitBuckets-1)].Add(1)
				depart = depart.Add(time.Duration(float64(n*8) / prof.Rate * float64(time.Second)))
				free = depart
			}
			ch <- chunk{at: depart.Add(prof.Delay), b: append([]byte(nil), buf[:n]...)}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				_ = dst.Close()
			}
			break
		}
	}
	close(ch)
	wg.Wait()
	s.mu.Lock()
	delete(s.tcpConns, src)
	delete(s.tcpConns, dst)
	s.mu.Unlock()
}
