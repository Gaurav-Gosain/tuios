package trpclient

import (
	"context"
	"errors"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/reach"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

type peerTextError struct{ err error }

func (e *peerTextError) Error() string { return invisible.OneLine(e.err.Error()) }
func (e *peerTextError) Unwrap() error { return e.err }

func (e *peerTextError) As(target any) bool {
	switch t := target.(type) {
	case **transport.CloseError:
		if ce, ok := errors.AsType[*transport.CloseError](e.err); ok {
			c := *ce
			c.Reason = invisible.OneLine(c.Reason)
			*t = &c
			return true
		}
	case **session.TokenRefusedError:
		if te, ok := errors.AsType[*session.TokenRefusedError](e.err); ok {
			*t = &session.TokenRefusedError{Reason: invisible.OneLine(te.Reason)}
			return true
		}
	case **session.ForwardError:
		if fe, ok := errors.AsType[*session.ForwardError](e.err); ok {
			*t = &session.ForwardError{Code: fe.Code, Message: invisible.OneLine(fe.Message)}
			return true
		}
	}
	return false
}

func cleanErr(err error) error {
	if err == nil {
		return nil
	}
	if s := err.Error(); invisible.OneLine(s) == s {
		return err
	}
	return &peerTextError{err}
}

func dial(ctx context.Context, d *transport.Dialer, addr string) (transport.Conn, error) {
	conn, err := d.Dial(ctx, addr)
	return conn, cleanErr(err)
}

func handshake(ctx context.Context, conn transport.Conn, cfg *session.ClientConfig) (*session.ClientSession, error) {
	cs, err := session.Handshake(ctx, conn, cfg)
	return cs, cleanErr(err)
}

func newPaths(cfg reach.Config) (*reach.PathConn, error) {
	if cfg.Logf != nil {
		cfg.Logf = invisible.Logf(cfg.Logf)
	}
	pc, err := reach.New(cfg)
	return pc, cleanErr(err)
}

func waitUp(ctx context.Context, pc *reach.PathConn) error { return cleanErr(pc.WaitUp(ctx)) }

func dialPacket(ctx context.Context, d *transport.Dialer, pt *transport.PacketTransport, to reach.NodeAddr) (transport.Conn, error) {
	conn, err := d.DialPacket(ctx, pt, to)
	if err != nil {
		return nil, cleanErr(err)
	}
	return conn, nil
}

func meet(pc *reach.PathConn, conn transport.Conn) (*reach.Meeting, error) {
	m, err := pc.Meet(conn, true)
	return m, cleanErr(err)
}

func offerPaths(ctx context.Context, m *reach.Meeting) ([]byte, error) {
	body, err := m.Offer(ctx)
	return body, cleanErr(err)
}

func answerPaths(m *reach.Meeting, body []byte) error { return cleanErr(m.Answer(body)) }

func causeOf(conn transport.Conn) error { return cleanErr(transport.Cause(conn)) }

func openStream(ctx context.Context, conn transport.Conn, open session.StreamOpen, p *session.Pacer) (transport.Stream, error) {
	st, err := session.OpenStream(ctx, conn, open, p)
	if err != nil {
		return nil, cleanErr(err)
	}
	return cleanStream{st}, nil
}

func acceptStream(ctx context.Context, conn transport.Conn) (session.StreamOpen, transport.Stream, error) {
	open, st, err := session.AcceptStream(ctx, conn)
	if err != nil {
		return open, nil, cleanErr(err)
	}
	return open, cleanStream{st}, nil
}

func openForward(ctx context.Context, conn transport.Conn, id uint64, port uint16) (*session.ForwardConn, error) {
	fc, err := session.OpenForward(ctx, conn, id, port, session.PacerFor(conn))
	return fc, cleanErr(err)
}

type cleanStream struct{ transport.Stream }

func (s cleanStream) Read(p []byte) (int, error) {
	n, err := s.Stream.Read(p)
	return n, cleanErr(err)
}

func (s cleanStream) Write(p []byte) (int, error) {
	n, err := s.Stream.Write(p)
	return n, cleanErr(err)
}

func (s cleanStream) CloseWrite() error { return cleanErr(s.Stream.CloseWrite()) }

func (s cleanStream) Close() error { return cleanErr(s.Stream.Close()) }

func (s cleanStream) SetReadDeadline(t time.Time) error {
	return cleanErr(s.Stream.SetReadDeadline(t))
}

func (s cleanStream) SetWriteDeadline(t time.Time) error {
	return cleanErr(s.Stream.SetWriteDeadline(t))
}

func receiveDatagram(conn transport.Conn) ([]byte, error) {
	b, err := conn.ReceiveDatagram(conn.Context())
	return b, cleanErr(err)
}

func sendDatagram(conn transport.Conn, b []byte) error { return cleanErr(conn.SendDatagram(b)) }

type control struct{ *session.Control }

func newControl(cs *session.ClientSession, interval time.Duration) *control {
	return &control{session.ClientControl(cs, interval)}
}

func (c *control) Err() error { return cleanErr(c.Control.Err()) }

func (c *control) Send(t frame.Type, body []byte) error { return cleanErr(c.Control.Send(t, body)) }

func (c *control) Recv(ctx context.Context) (session.Frame, error) {
	f, err := c.Control.Recv(ctx)
	return f, cleanErr(err)
}

func cleanHint(h *tuiosession.VerbHint) {
	if h == nil {
		return
	}
	for _, s := range []*string{&h.Verb, &h.Command, &h.Param, &h.DidYouMean, &h.Detail, &h.Confirm, &h.Table, &h.Host} {
		*s = invisible.OneLine(*s)
	}
	for _, l := range [][]string{h.Accepted, h.Available, h.Missing} {
		for i := range l {
			l[i] = invisible.OneLine(l[i])
		}
	}
}
