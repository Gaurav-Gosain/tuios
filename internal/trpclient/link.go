package trpclient

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const maxLinkAnswer = 2048

type linkOpen struct {
	Human     bool   `json:"human,omitempty"`
	From      string `json:"from,omitempty"`
	HalfClose bool   `json:"half_close,omitempty"`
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
		pacer = session.NewPacer(conn.RTTStats)
	}
	st, err := session.OpenStream(ctx, conn, session.StreamOpen{Family: uint32(fam), Link: body}, pacer)
	if err != nil {
		return nil, err
	}
	return &linkConn{streamConn: streamConn{Stream: st, conn: conn}}, nil
}

// LinkAddr is the TRP server of a host link: TRPAddr, or else the machine
// of Addr without its user. The port is DefaultPort when the address names
// none.
func LinkAddr(h federation.Host) string {
	addr := h.TRPAddr
	if addr == "" {
		addr = h.Addr
		if i := strings.LastIndex(addr, "@"); i >= 0 {
			addr = addr[i+1:]
		}
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), strconv.Itoa(DefaultPort))
	}
	return addr
}

// DialLink opens the TRP link of a host whose transport is trp, with the
// pin kept for its server and the SSH keys of ssh-agent and ~/.ssh.
func DialLink(ctx context.Context, h federation.Host) (federation.StreamLink, error) {
	addr := LinkAddr(h)
	pin, ok, err := LookupPin(addr)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errfmt.Errorf("no TRP pin is kept for %s. Run 'tuios connect %s' once to keep it", addr, h.Name)
	}
	c, err := Dial(ctx, Options{Addr: addr, Pin: pin, Build: "tuios-daemon"})
	if err != nil {
		return nil, err
	}
	return hostLink{c}, nil
}

type hostLink struct{ c *Client }

func (l hostLink) OpenStream(ctx context.Context, info federation.StreamOpen) (io.ReadWriteCloser, error) {
	return l.c.OpenLink(ctx, info)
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

// ErrLinkRefused reports a link stream the server did not take.
var ErrLinkRefused = errors.New("the TRP server refused the link stream")

type linkConn struct {
	streamConn
	once sync.Once
	err  error
}

func (l *linkConn) Read(p []byte) (int, error) {
	l.once.Do(func() { l.err = readLinkAnswer(l.Stream) })
	if l.err != nil {
		return 0, l.err
	}
	return l.Stream.Read(p)
}

func (l *linkConn) CloseWrite() error { return l.Stream.CloseWrite() }

func readLinkAnswer(r io.Reader) error {
	br := byteReader{r: r}
	t, err := binary.ReadUvarint(&br)
	if err != nil {
		return err
	}
	n, err := binary.ReadUvarint(&br)
	if err != nil {
		return err
	}
	if frame.Type(t) != frame.TypeError || n > maxLinkAnswer {
		return errfmt.Errorf("%w: the first frame is not an answer", ErrLinkRefused)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return err
	}
	var e session.ErrorMsg
	if err := e.Decode(body); err != nil {
		return err
	}
	if e.Code != session.CodeOK {
		return errfmt.Errorf("%w: %s", ErrLinkRefused, e.Message)
	}
	return nil
}

type byteReader struct{ r io.Reader }

func (b *byteReader) ReadByte() (byte, error) {
	var one [1]byte
	_, err := io.ReadFull(b.r, one[:])
	return one[0], err
}
