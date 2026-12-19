package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

const forwardChunk = 32 << 10

// ForwardError is a forward that the server refused, with its Error frame.
type ForwardError struct {
	Code    uint64
	Message string
}

func (e *ForwardError) Error() string {
	return fmt.Sprintf("trp: the server refused the forward: %s", e.Message)
}

// ForwardConn is one forwarded connection on a forward stream. Read and Write
// carry its bytes. CloseWrite ends this side, and the peer reads EOF.
type ForwardConn struct {
	st  transport.Stream
	r   *frame.Reader
	wmu sync.Mutex
	w   *frame.Writer
	buf []byte
}

// OpenForward opens a forward stream to port on the loopback of the server
// and waits until the server has reached the port. id names the forward in
// StreamOpen.
func OpenForward(ctx context.Context, c transport.Conn, id uint64, port uint16, p *Pacer) (*ForwardConn, error) {
	st, err := OpenStream(ctx, c, StreamOpen{Family: uint32(frame.FamilyForward), Transfer: id}, p)
	if err != nil {
		return nil, err
	}
	fc := newForwardConn(st)
	open := ForwardOpen{Port: uint32(port)}
	if err := fc.w.WriteFrame(frame.TypeForwardOpen, open.Append(nil)); err != nil {
		st.Abort(CodeOK)
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = st.SetReadDeadline(dl)
	}
	f, err := fc.r.Next()
	_ = st.SetReadDeadline(time.Time{})
	if err != nil {
		st.Abort(CodeOK)
		return nil, err
	}
	switch f.Type {
	case frame.TypeError:
		var e ErrorMsg
		_ = e.Decode(f.Body)
		_ = st.Close()
		return nil, &ForwardError{Code: e.Code, Message: e.Message}
	case frame.TypeForwardData:
		return fc, nil
	}
	st.Abort(CodeProtocol)
	return nil, ErrProtocol
}

// AcceptForward reads the ForwardOpen of a forward stream on the server. The
// server then calls Ready once it has reached the port, or refuses the
// stream with an Error frame.
func AcceptForward(st transport.Stream) (*ForwardConn, uint16, error) {
	fc := newForwardConn(st)
	_ = st.SetReadDeadline(time.Now().Add(openTimeout))
	f, err := fc.r.Next()
	_ = st.SetReadDeadline(time.Time{})
	if err != nil {
		return nil, 0, err
	}
	var open ForwardOpen
	if f.Type != frame.TypeForwardOpen || open.Decode(f.Body) != nil || open.Port == 0 {
		return nil, 0, ErrProtocol
	}
	return fc, uint16(open.Port), nil
}

// Refuse ends the forward with an Error frame that says why.
func (fc *ForwardConn) Refuse(code uint64, why string) {
	e := ErrorMsg{Code: code, Message: why}
	fc.wmu.Lock()
	_ = fc.w.WriteFrame(frame.TypeError, e.Append(nil))
	fc.wmu.Unlock()
	_ = fc.st.Close()
}

// Ready tells the client that the server reached the port.
func (fc *ForwardConn) Ready() error {
	fc.wmu.Lock()
	defer fc.wmu.Unlock()
	return fc.w.WriteFrame(frame.TypeForwardData, nil)
}

func newForwardConn(st transport.Stream) *ForwardConn {
	return &ForwardConn{st: st, r: frame.NewReader(st), w: frame.NewWriter(st)}
}

// Read reads bytes of the forwarded connection.
func (fc *ForwardConn) Read(b []byte) (int, error) {
	for len(fc.buf) == 0 {
		f, err := fc.r.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, io.EOF
			}
			return 0, err
		}
		if f.Type != frame.TypeForwardData {
			continue
		}
		var d ForwardData
		if d.Decode(f.Body) != nil {
			return 0, ErrProtocol
		}
		fc.buf = d.Data
	}
	n := copy(b, fc.buf)
	fc.buf = fc.buf[n:]
	return n, nil
}

// Write writes bytes of the forwarded connection.
func (fc *ForwardConn) Write(b []byte) (int, error) {
	fc.wmu.Lock()
	defer fc.wmu.Unlock()
	n := 0
	for n < len(b) {
		end := min(n+forwardChunk, len(b))
		d := ForwardData{Data: b[n:end]}
		if err := fc.w.WriteFrame(frame.TypeForwardData, d.Append(nil)); err != nil {
			return n, err
		}
		n = end
	}
	return n, nil
}

// CloseWrite ends this side of the connection.
func (fc *ForwardConn) CloseWrite() error { return fc.st.CloseWrite() }

// Close ends the stream both ways.
func (fc *ForwardConn) Close() error { return fc.st.Close() }

// Abort resets the stream, for a connection that failed.
func (fc *ForwardConn) Abort() { fc.st.Abort(CodeOK) }
