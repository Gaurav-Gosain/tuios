package session

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

const maxOpenBody = 256

const openTimeout = 10 * time.Second

// ErrUnknownFamily reports a stream of a family this build does not know.
// The receiver refuses the stream with an Error frame and a reset.
var ErrUnknownFamily = errors.New("trp: unknown stream family")

type bulkSetter interface{ SetBulk(bool) }

// OpenStream opens a stream of the family open names and writes the
// StreamOpen frame. A stream of a bulk family (graphics, transfer, forward)
// is paced by p and, on the TCP carrier, sent in the bulk lane. A nil p
// leaves it unpaced.
func OpenStream(ctx context.Context, c transport.Conn, open StreamOpen, p *Pacer) (transport.Stream, error) {
	fam := frame.Family(open.Family)
	if !fam.Known() {
		return nil, ErrUnknownFamily
	}
	st, err := c.OpenStream(ctx)
	if err != nil {
		return nil, err
	}
	buf, err := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
	if err != nil {
		st.Abort(CodeProtocol)
		return nil, err
	}
	if fam.Bulk() {
		if b, ok := st.(bulkSetter); ok {
			b.SetBulk(true)
		}
	}
	if _, err := st.Write(buf); err != nil {
		st.Abort(CodeProtocol)
		return nil, err
	}
	if !fam.Bulk() {
		return st, nil
	}
	return PaceStream(st, p), nil
}

// PaceStream returns st with its writes paced by p, in chunks small enough
// that the pacer can space them. A nil p returns st as it is. The server uses
// it on a bulk stream the client opened, because only the writer can pace.
func PaceStream(st transport.Stream, p *Pacer) transport.Stream {
	if p == nil {
		return st
	}
	return &pacedStream{Stream: st, p: p.stream()}
}

// AcceptStream waits for the peer's next stream and reads its StreamOpen
// frame. It refuses a stream of an unknown family and goes on to the next.
func AcceptStream(ctx context.Context, c transport.Conn) (StreamOpen, transport.Stream, error) {
	for {
		st, err := c.AcceptStream(ctx)
		if err != nil {
			return StreamOpen{}, nil, err
		}
		_ = st.SetReadDeadline(time.Now().Add(openTimeout))
		open, err := readOpen(st)
		_ = st.SetReadDeadline(time.Time{})
		if err != nil {
			st.Abort(CodeProtocol)
			continue
		}
		fam := frame.Family(open.Family)
		if !fam.Known() {
			e := ErrorMsg{Code: CodeProtocol, Message: ErrUnknownFamily.Error()}
			if b, err := frame.Append(nil, frame.TypeError, e.Append(nil)); err == nil {
				_, _ = st.Write(b)
			}
			_ = st.Close()
			continue
		}
		if fam.Bulk() {
			if b, ok := st.(bulkSetter); ok {
				b.SetBulk(true)
			}
		}
		return open, st, nil
	}
}

func readOpen(r io.Reader) (StreamOpen, error) {
	var open StreamOpen
	t, err := readUvarint(r)
	if err != nil {
		return open, err
	}
	n, err := readUvarint(r)
	if err != nil {
		return open, err
	}
	if frame.Type(t) != frame.TypeStreamOpen || n > maxOpenBody {
		return open, ErrProtocol
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return open, err
	}
	if err := open.Decode(body); err != nil {
		return open, err
	}
	return open, nil
}

func readUvarint(r io.Reader) (uint64, error) {
	var b [binary.MaxVarintLen64]byte
	for i := range b {
		if _, err := io.ReadFull(r, b[i:i+1]); err != nil {
			return 0, err
		}
		if b[i] < 0x80 {
			v, n := binary.Uvarint(b[:i+1])
			if n <= 0 || n != i+1 || (i > 0 && b[i] == 0) {
				return 0, ErrProtocol
			}
			return v, nil
		}
	}
	return 0, ErrProtocol
}

const pacedChunk = 16 << 10

type pacedStream struct {
	transport.Stream
	p *Pacer
}

func (s *pacedStream) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		n := min(len(b), s.p.chunk())
		if err := s.p.Wait(context.Background(), n); err != nil {
			return written, err
		}
		at := s.p.now()
		m, err := s.Stream.Write(b[:n])
		s.p.wrote(m, s.p.now().Sub(at))
		written += m
		if err != nil {
			return written, err
		}
		b = b[n:]
	}
	return written, nil
}
