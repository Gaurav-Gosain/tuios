package trpclient

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/linkresume"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

const maxLinkAnswer = 2048

type linkOpen struct {
	command   bool
	Human     bool   `json:"human,omitempty"`
	From      string `json:"from,omitempty"`
	HalfClose bool   `json:"half_close,omitempty"`
	Resume    string `json:"resume,omitempty"`
	Again     bool   `json:"again,omitempty"`
	Recv      uint64 `json:"recv,omitempty"`
}

// OpenLink opens one stream of a host link: a connection to the daemon on
// the server, made the way tuios stdio-proxy makes it for a stream of an
// SSH link. It does not wait for the server. The first Read returns the
// refusal of the server, when it refused the stream.
func (c *Client) OpenLink(ctx context.Context, open federation.StreamOpen) (net.Conn, error) {
	conn, _, err := c.waitUp(ctx)
	if err != nil {
		return nil, err
	}
	if !open.Bulk && c.linkResume() {
		return c.openResumable(ctx, conn, linkOpen{command: open.Command, Human: open.Human, From: open.From, HalfClose: open.HalfClose})
	}
	body, err := jsonx.Marshal(linkOpen{Human: open.Human, From: open.From, HalfClose: open.HalfClose})
	if err != nil {
		return nil, err
	}
	if string(body) == "{}" {
		body = nil
	}
	if len(body) > session.MaxLinkOpen {
		return nil, errfmt.Errorf("the link stream header is %d bytes, more than %d", len(body), session.MaxLinkOpen)
	}
	fam := frame.FamilyLink
	if open.Bulk {
		fam = frame.FamilyLinkBulk
	}
	var pacer *session.Pacer
	if open.Bulk {
		pacer = session.PacerFor(conn)
	}
	st, err := openStream(ctx, conn, session.StreamOpen{Family: uint32(fam), Link: body}, pacer)
	if err != nil {
		return nil, err
	}
	return &linkConn{c: c, streamConn: streamConn{Stream: st, conn: conn}}, nil
}

// LinkAddr is the TRP server of a host link: TRPAddr, with DefaultPort when
// it names no port, or else the machine of Addr on DefaultPort. A port in
// Addr is the SSH port, so it is dropped.
func LinkAddr(h federation.Host) string {
	if h.TRPAddr != "" {
		if _, _, err := net.SplitHostPort(h.TRPAddr); err == nil {
			return h.TRPAddr
		}
		return net.JoinHostPort(strings.Trim(h.TRPAddr, "[]"), strconv.Itoa(DefaultPort))
	}
	return net.JoinHostPort(LinkMachine(h.Addr), strconv.Itoa(DefaultPort))
}

// LinkMachine is the machine of an SSH address such as me@build:2222: the
// address without its user and its port.
func LinkMachine(addr string) string {
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		addr = addr[i+1:]
	}
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return strings.Trim(addr, "[]")
}

// LinkTarget is the server of a host whose transport is trp, and its pin. The
// trp_addr of the host is an address or the node id of the server.
func LinkTarget(h federation.Host) (Target, transport.Pin, error) {
	if looksLikeNode(h.TRPAddr) {
		t, err := ParseURI("tuios://" + h.TRPAddr)
		if err != nil {
			return t, transport.Pin{}, err
		}
		pin, err := ResolveNode(&t)
		return t, pin, err
	}
	addr := LinkAddr(h)
	host, p, err := net.SplitHostPort(addr)
	if err != nil {
		return Target{}, transport.Pin{}, errfmt.Errorf("the address %q of %s is not valid: %w", addr, h.Name, err)
	}
	t := Target{Host: host}
	if t.Port, err = strconv.Atoi(p); err != nil {
		return t, transport.Pin{}, errfmt.Errorf("the port of %q of %s is not a number", addr, h.Name)
	}
	pin, ok, err := LookupPin(addr)
	if err != nil {
		return t, pin, err
	}
	if !ok {
		return t, pin, errfmt.Errorf("no TRP pin is kept for %s. Set transport = \"ssh\" for %s, run 'tuios connect %s' to keep the pin, then set transport = \"trp\" again", addr, h.Name, h.Name)
	}
	return t, pin, nil
}

// DialLink opens the TRP link of a host whose transport is trp, with the
// pin kept for its server and the SSH keys of ssh-agent and ~/.ssh.
func DialLink(ctx context.Context, h federation.Host) (federation.StreamLink, error) {
	t, pin, err := LinkTarget(h)
	if err != nil {
		return nil, err
	}
	logf := func(format string, args ...any) {
		tuiosession.LogBasic("host "+h.Name+": "+format, args...)
	}
	opts := Options{Addr: t.DialAddr(), Pin: pin, Build: "tuios-daemon", LinkResume: true, PreferQUIC: true, HostAttach: true, StateSync: true, Predict: PredictOn, Logf: logf}
	if err := opts.UseRelays(t); err != nil {
		return nil, err
	}
	c, err := Dial(ctx, opts)
	if errors.Is(err, session.ErrRefused) {
		return nil, &federation.LinkRefusal{Reason: "The host accepted none of your SSH keys. Check authorized_keys on the host.", Err: err}
	}
	if err != nil {
		return nil, err
	}
	if err := c.Keep(t.DialAddr()); err != nil {
		logf("cannot keep the node of the server: %v", err)
	}
	return hostLink{c}, nil
}

func (c *Client) linkResume() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opts.LinkResume && c.caps&linkresume.Cap != 0
}

func newStreamID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *Client) openResumable(ctx context.Context, conn transport.Conn, lo linkOpen) (net.Conn, error) {
	lo.Resume = newStreamID()
	var rc *linkresume.Conn
	rc = linkresume.New(linkresume.Options{OnLost: func() {
		if lo.command && rc.Received() == 0 {
			rc.Fail(ErrLost)
			return
		}
		c.reattach(rc, lo)
	}})
	c.pmu.Lock()
	c.links[rc] = struct{}{}
	c.pmu.Unlock()
	go func() {
		<-rc.Done()
		c.pmu.Lock()
		delete(c.links, rc)
		c.pmu.Unlock()
	}()
	st, err := c.openLinkStream(ctx, conn, lo)
	if err != nil {
		rc.Fail(err)
		return nil, err
	}
	go func() { _ = rc.Attach(&openingStream{Stream: st, link: rc, once: lo.command}, 0) }()
	return &resumableConn{Conn: rc, c: c, conn: conn}, nil
}

type openingStream struct {
	transport.Stream
	link     *linkresume.Conn
	once     bool
	accepted atomic.Bool
}

func (s *openingStream) Read(p []byte) (int, error) {
	if !s.accepted.Load() {
		peer, err := answerAndAck(s.Stream)
		if err == nil && peer != 0 {
			err = linkresume.ErrDesync
		}
		if err != nil {
			if s.once || errors.Is(err, ErrLinkRefused) || errors.Is(err, linkresume.ErrDesync) {
				s.link.Fail(err)
			}
			return 0, err
		}
		s.accepted.Store(true)
	}
	return s.Stream.Read(p)
}

func (s *openingStream) Write(p []byte) (int, error) {
	n, err := s.Stream.Write(p)
	if err != nil && !s.accepted.Load() {
		return len(p), nil
	}
	return n, err
}

func (c *Client) openLinkStream(ctx context.Context, conn transport.Conn, lo linkOpen) (transport.Stream, error) {
	body, err := jsonx.Marshal(lo)
	if err != nil {
		return nil, err
	}
	if len(body) > session.MaxLinkOpen {
		return nil, errfmt.Errorf("the link stream header is %d bytes, more than %d", len(body), session.MaxLinkOpen)
	}
	return openStream(ctx, conn, session.StreamOpen{Family: uint32(frame.FamilyLink), Link: body}, nil)
}

func answerAndAck(st transport.Stream) (uint64, error) {
	if err := readLinkAnswer(st); err != nil {
		return 0, err
	}
	return linkresume.ReadAck(st)
}

const reattachGap = 200 * time.Millisecond

func (c *Client) reattach(rc *linkresume.Conn, lo linkOpen) {
	lo.Again = true
	for {
		select {
		case <-rc.Done():
			return
		default:
		}
		conn, _, err := c.waitUp(c.ctx)
		if err != nil {
			rc.Fail(err)
			return
		}
		lo.Recv = rc.Received()
		ctx, cancel := context.WithTimeout(c.ctx, streamOpenWait)
		st, err := c.openLinkStream(ctx, conn, lo)
		cancel()
		if err == nil {
			peer, aerr := answerAndAck(st)
			if aerr == nil {
				_ = rc.Attach(st, peer)
				return
			}
			st.Abort(session.CodeOK)
			if errors.Is(aerr, ErrLinkRefused) {
				rc.Fail(aerr)
				return
			}
		}
		select {
		case <-rc.Done():
			return
		case <-c.ctx.Done():
			rc.Fail(ErrClosed)
			return
		case <-conn.Context().Done():
		case <-time.After(reattachGap):
		}
	}
}

const streamOpenWait = 10 * time.Second

type resumableConn struct {
	*linkresume.Conn
	c    *Client
	conn transport.Conn
}

func (r *resumableConn) Read(p []byte) (int, error) {
	n, err := r.Conn.Read(p)
	if n > 0 {
		r.c.linkActivity.Add(1)
	}
	return n, err
}

func (l hostLink) LinkActivity() uint64 { return l.c.linkActivity.Load() }

func (r *resumableConn) LocalAddr() net.Addr  { return r.conn.LocalAddr() }
func (r *resumableConn) RemoteAddr() net.Addr { return r.conn.RemoteAddr() }

func (l hostLink) Reconnect() { l.c.Reconnect() }

func (l hostLink) Down() time.Duration { return l.c.Down() }

func (l hostLink) Kind() string { return l.c.Kind() }

// Link returns the host link for this client.
func (c *Client) Link() federation.StreamLink { return hostLink{c} }

type hostLink struct{ c *Client }

func (l hostLink) OpenStream(ctx context.Context, info federation.StreamOpen) (io.ReadWriteCloser, error) {
	if info.Attach && l.c.hostAttach() {
		return l.c.AttachLink(info)
	}
	return l.c.OpenLink(ctx, info)
}

func (c *Client) hostAttach() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.caps&trplink.CapHostAttach != 0
}

func (l hostLink) Done() <-chan struct{} { return l.c.ctx.Done() }

func (l hostLink) Err() error {
	l.c.mu.Lock()
	defer l.c.mu.Unlock()
	if l.c.err == ErrClosed {
		return nil
	}
	return l.c.err
}

func (l hostLink) Close() error { return l.c.Close() }

func (l hostLink) PathStats() federation.PathStats {
	l.c.mu.Lock()
	conn := l.c.conn
	l.c.mu.Unlock()
	if conn == nil {
		return federation.PathStats{}
	}
	rtt := conn.RTTStats()
	st := federation.PathStats{RTT: rtt.Smoothed, MinRTT: rtt.Min, Carrier: conn.Kind().String()}
	p := l.c.path(conn)
	st.Via, st.Relay, st.Remote = federation.ViaDirect, p.Relay, p.Remote
	if p.Relay != "" {
		st.Via = federation.ViaRelay
	}
	if p, ok := session.PacerStatsFor(conn); ok {
		st.CopyRate, st.CopyDelay = p.Rate, p.Slack
	}
	if lr, ok := conn.(transport.LossReporter); ok {
		st.Sent, st.Lost = lr.LossStats()
	}
	return st
}

// ErrLinkRefused reports a link stream the server did not take.
var ErrLinkRefused = errors.New("the TRP server refused the link stream")

type linkConn struct {
	streamConn
	c    *Client
	once sync.Once
	err  error
}

func (l *linkConn) Read(p []byte) (int, error) {
	l.once.Do(func() { l.err = readLinkAnswer(l.Stream) })
	if l.err != nil {
		return 0, l.err
	}
	n, err := l.Stream.Read(p)
	if n > 0 {
		l.c.linkActivity.Add(1)
	}
	return n, err
}

func (l *linkConn) CloseWrite() error { return l.Stream.CloseWrite() }

func readLinkAnswer(r io.Reader) error {
	e, err := readAnswer(r)
	if err != nil {
		return err
	}
	if e.Code == session.CodeOK {
		return nil
	}
	reason := trplink.CleanReason(e.Message)
	if e.Code == session.CodeNotAllowed && strings.HasPrefix(reason, trplink.ReasonConns) {
		return &federation.LinkRefusal{Reason: "This key has too many connections to the daemon. Close a connection and try again.", Err: ErrLinkRefused}
	}
	denied := strings.HasPrefix(reason, trplink.ReasonFamily) || strings.HasPrefix(reason, "link-peer refused:")
	if e.Code == session.CodeNotAuthorized || e.Code == session.CodeNotAllowed && denied {
		return &federation.LinkRefusal{Reason: reason, Err: ErrLinkRefused}
	}
	return errfmt.Errorf("%w: %s", ErrLinkRefused, reason)
}

func readAnswer(r io.Reader) (session.ErrorMsg, error) {
	var e session.ErrorMsg
	br := byteReader{r: r}
	t, err := binary.ReadUvarint(&br)
	if err != nil {
		return e, err
	}
	n, err := binary.ReadUvarint(&br)
	if err != nil {
		return e, err
	}
	if frame.Type(t) != frame.TypeError || n > maxLinkAnswer {
		return e, errfmt.Errorf("%w: the first frame is not an answer", ErrLinkRefused)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return e, err
	}
	err = e.Decode(body)
	e.Message = trplink.CleanReason(e.Message)
	return e, err
}

type byteReader struct{ r io.Reader }

func (b *byteReader) ReadByte() (byte, error) {
	var one [1]byte
	_, err := io.ReadFull(b.r, one[:])
	return one[0], err
}
