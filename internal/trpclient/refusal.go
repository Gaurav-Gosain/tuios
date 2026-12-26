package trpclient

import (
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

const closeWait = 50 * time.Millisecond

// Refusal finds the reason the server gave in err. refused is false when the
// text can also be another failure of a verb or a transfer, such as a file
// that is not there. The reason is clean text, but another machine wrote it:
// compare it with the reasons of trplink.
func Refusal(err error) (reason string, refused bool) {
	if pe, ok := errors.AsType[*trplink.PeerError](err); ok {
		return pe.Message, true
	}
	if fe, ok := errors.AsType[*session.ForwardError](err); ok {
		return fe.Message, true
	}
	if ce, ok := errors.AsType[*transport.CloseError](err); ok && ce.Remote && ce.Code == session.CodeNotAllowed {
		return ce.Reason, true
	}
	if te, ok := errors.AsType[*trplink.TransferError](err); ok {
		return te.Msg, false
	}
	if ve, ok := errors.AsType[*tuiosession.VerbCallError](err); ok && ve.Code == "" {
		return ve.Message, false
	}
	return "", false
}

func lostReason(conn transport.Conn, why error) *trplink.PeerError {
	if _, ok := errors.AsType[*transport.CloseError](why); ok {
		return closeReason(why)
	}
	select {
	case <-conn.Context().Done():
	case <-time.After(closeWait):
	}
	return closeReason(causeOf(conn))
}

func closeReason(why error) *trplink.PeerError {
	ce, ok := errors.AsType[*transport.CloseError](why)
	if !ok || !ce.Remote || ce.Code != session.CodeNotAllowed || strings.HasPrefix(ce.Reason, trplink.ReasonSessionGone) {
		return nil
	}
	return &trplink.PeerError{Message: ce.Reason}
}

type attachConn struct {
	net.Conn
	b *bridge
}

// ReconnectState reports when the current loss began, or zero while connected.
// The channel closes at the next transition. A terminal error ends the watch.
func (a *attachConn) ReconnectState() (time.Time, <-chan struct{}) {
	c := a.b.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return time.Time{}, nil
	}
	if !c.lostAt.IsZero() {
		return c.lostAt, c.up
	}
	if c.down == nil {
		c.down = make(chan struct{})
	}
	return time.Time{}, c.down
}

func (a *attachConn) Read(p []byte) (int, error) {
	n, err := a.Conn.Read(p)
	return n, a.b.reason(err)
}

func (a *attachConn) Write(p []byte) (int, error) {
	n, err := a.Conn.Write(p)
	return n, a.b.reason(err)
}

func (b *bridge) reason(err error) error {
	if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if pe, ok := errors.AsType[*trplink.PeerError](b.err); ok {
		return &refusedError{why: pe, err: err}
	}
	return err
}

type refusedError struct {
	why *trplink.PeerError
	err error
}

func (e *refusedError) Error() string   { return e.why.Error() }
func (e *refusedError) Unwrap() []error { return []error{e.why, e.err} }
