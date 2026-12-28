package transport

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// RaceDelay is how long a Dialer gives QUIC before it starts TCP too.
const RaceDelay = 250 * time.Millisecond

// QUICFailureTTL is how long a Dialer remembers that QUIC failed for a host
// and goes straight to TCP.
const QUICFailureTTL = 24 * time.Hour

// Network opens the sockets of a Dialer in place of the operating system,
// such as a tailnet that runs inside the process.
type Network interface {
	// DialContext connects to addr, as net.Dialer does.
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
	// ListenPacket opens a UDP socket that reaches addr, and gives addr as
	// the socket names it. The caller closes the socket.
	ListenPacket(ctx context.Context, addr string) (net.PacketConn, net.Addr, error)
}

// Dialer opens client connections to one pinned server.
type Dialer struct {
	// Pin is the server key the client accepts. Required.
	Pin Pin
	// ServerName goes in the TLS SNI. The pin, not the name, authenticates.
	ServerName string
	// Failures remembers hosts where QUIC failed. Nil keeps no memory.
	Failures *FailureCache
	// RaceDelay overrides RaceDelay when not zero.
	RaceDelay time.Duration
	// NoQUIC and NoTCP turn off one carrier.
	NoQUIC bool
	NoTCP  bool
	// Net opens the sockets. Nil is the operating system.
	Net Network

	once    sync.Once
	session tls.ClientSessionCache
}

func (d *Dialer) tlsConfig() *tls.Config {
	d.once.Do(func() { d.session = tls.NewLRUClientSessionCache(32) })
	name := d.ServerName
	if name == "" {
		name = "tuios"
	}
	return clientTLS(d.Pin, name, d.session)
}

type dialResult struct {
	c    Conn
	quic bool
	err  error
}

// Dial connects to addr (host:port). It starts QUIC at once and TCP after
// the race delay, or at once when QUIC fails first. The first carrier up
// wins and the other is closed. When the cache says QUIC failed for addr in
// the last 24 hours, it dials TCP only.
//
// A QUIC failure is recorded only when TCP worked, so a server that is down
// does not turn QUIC off. When TCP wins while QUIC is still trying, the QUIC
// attempt runs on to its handshake timeout in the background, so a network
// that drops UDP is recorded and the next Dial does not wait.
func (d *Dialer) Dial(ctx context.Context, addr string) (Conn, error) {
	if d.Pin.IsZero() {
		return nil, errors.New("trp: the dialer has no server pin")
	}
	useQUIC := !d.NoQUIC && !d.Failures.Failed(addr)
	useTCP := !d.NoTCP
	if !useQUIC && !useTCP {
		return nil, errors.New("trp: no carrier is left to try")
	}
	cfg := d.tlsConfig()
	results := make(chan dialResult, 2)
	tcpWon := make(chan struct{})
	var quicErred atomic.Bool
	pending := 0

	tcpStarted := false
	startTCP := func() {
		if tcpStarted || !useTCP {
			return
		}
		tcpStarted = true
		pending++
		go func() {
			c, err := dialTCP(ctx, d.Net, addr, cfg)
			results <- dialResult{c: c, err: err}
		}()
	}
	if useQUIC {
		pending++
		go func() {
			qctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
			defer cancel()
			stop := context.AfterFunc(ctx, func() {
				if !closedNow(tcpWon) {
					cancel()
				}
			})
			defer stop()
			c, err := dialQUIC(qctx, d.Net, addr, cfg.Clone())
			if err != nil {
				quicErred.Store(true)
				if closedNow(tcpWon) {
					d.Failures.Record(addr)
				}
				results <- dialResult{quic: true, err: err}
				return
			}
			select {
			case <-c.HandshakeComplete():
				d.Failures.Clear(addr)
			default:
				go d.watchEarly(c, addr, cfg)
			}
			results <- dialResult{c: c, quic: true}
		}()
	} else {
		startTCP()
	}
	var raceTimer <-chan time.Time
	if useQUIC && useTCP {
		delay := d.RaceDelay
		if delay == 0 {
			delay = RaceDelay
		}
		t := time.NewTimer(delay)
		defer t.Stop()
		raceTimer = t.C
	}
	var firstErr error
	for {
		select {
		case <-raceTimer:
			raceTimer = nil
			startTCP()
			continue
		case r := <-results:
			pending--
			if r.err == nil {
				if !r.quic {
					close(tcpWon)
					if quicErred.Load() {
						d.Failures.Record(addr)
					}
				}
				go closeLosers(results, pending)
				return r.c, nil
			}
			if firstErr == nil || r.quic {
				firstErr = r.err
			}
			if r.quic {
				raceTimer = nil
				startTCP()
			}
		}
		if pending == 0 {
			return nil, firstErr
		}
	}
}

func (d *Dialer) watchEarly(c *quicConn, addr string, cfg *tls.Config) {
	delay := d.RaceDelay
	if delay == 0 {
		delay = RaceDelay
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-c.HandshakeComplete():
		d.Failures.Clear(addr)
		return
	case <-c.Context().Done():
		return
	case <-t.C:
	}
	if d.NoTCP {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tc, err := dialTCP(ctx, d.Net, addr, cfg)
	if err != nil {
		return
	}
	_ = tc.CloseWithError(0, "probe")
	select {
	case <-c.HandshakeComplete():
		d.Failures.Clear(addr)
		return
	default:
	}
	d.Failures.Record(addr)
	_ = c.CloseWithError(CodeQUICStalled, "the QUIC handshake did not finish and TCP works")
}

// CodeQUICStalled is the close code of an early QUIC connection that Dial
// gave up on. Dial again: the next Dial goes to TCP.
const CodeQUICStalled = 0x7101

func closeLosers(results <-chan dialResult, n int) {
	for range n {
		if r := <-results; r.c != nil {
			_ = r.c.CloseWithError(0, "another carrier won")
		}
	}
}

func closedNow(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func dialTCP(ctx context.Context, n Network, addr string, cfg *tls.Config) (Conn, error) {
	if n == nil {
		n = &system{}
	}
	nc, err := n.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	tuneTCP(nc)
	tc := tls.Client(nc, cfg)
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = nc.Close()
		if errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) {
			return nil, fmt.Errorf("%w: %w", ErrDialRefused, err)
		}
		return nil, err
	}
	return newMuxConn(tc, tc, true), nil
}

type system struct{ net.Dialer }

func (*system) ListenPacket(ctx context.Context, addr string) (net.PacketConn, net.Addr, error) {
	return openUDP(ctx, nil, addr)
}

// ErrDialRefused reports a server that closed a new TCP connection before the
// TLS handshake ended, as a listener with too many waiting connections does.
var ErrDialRefused = errors.New("trp: the server closed the new connection, so it may be busy")

// FailureCache remembers hosts where QUIC failed. With a path it keeps the
// list in a file, one "addr unix-seconds" line per host, so a new process
// knows too. A nil cache remembers nothing.
type FailureCache struct {
	path string
	now  func() time.Time

	mu     sync.Mutex
	failed map[string]time.Time
}

// NewFailureCache returns a cache stored at path, or in memory when path is
// empty. A missing or unreadable file starts an empty cache.
func NewFailureCache(path string) *FailureCache {
	c := &FailureCache{path: path, now: time.Now, failed: map[string]time.Time{}}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			c.failed = parseFailures(string(b))
		}
	}
	return c
}

const maxFailureEntries = 1024

func parseFailures(s string) map[string]time.Time {
	out := map[string]time.Time{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() && len(out) < maxFailureEntries {
		addr, ts, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok || addr == "" {
			continue
		}
		sec, err := strconv.ParseInt(ts, 10, 64)
		if err != nil || sec <= 0 {
			continue
		}
		out[addr] = time.Unix(sec, 0)
	}
	return out
}

// Failed reports whether QUIC failed for addr within QUICFailureTTL.
func (c *FailureCache) Failed(addr string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.failed[addr]
	return ok && c.now().Sub(at) < QUICFailureTTL
}

// Record notes a QUIC failure for addr now.
func (c *FailureCache) Record(addr string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.failed[addr] = c.now()
	c.saveLocked()
	c.mu.Unlock()
}

// Clear forgets addr, after QUIC worked for it.
func (c *FailureCache) Clear(addr string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if _, ok := c.failed[addr]; ok {
		delete(c.failed, addr)
		c.saveLocked()
	}
	c.mu.Unlock()
}

func (c *FailureCache) saveLocked() {
	if c.path == "" {
		return
	}
	var b strings.Builder
	now := c.now()
	for addr, at := range c.failed {
		if now.Sub(at) >= QUICFailureTTL || strings.ContainsAny(addr, " \n") {
			continue
		}
		b.WriteString(addr)
		b.WriteByte(' ')
		b.WriteString(strconv.FormatInt(at.Unix(), 10))
		b.WriteByte('\n')
	}
	tmp := c.path + ".tmp"
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return
	}
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, c.path)
}
