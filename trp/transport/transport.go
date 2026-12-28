package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"time"
)

// ALPN is the application protocol name both carriers negotiate.
const ALPN = "tuios/1"

// Kind names the carrier under a Conn.
type Kind uint8

const (
	// KindQUIC is a QUIC connection.
	KindQUIC Kind = 1
	// KindTCP is TLS 1.3 over TCP with the stream multiplexer.
	KindTCP Kind = 2
)

func (k Kind) String() string {
	switch k {
	case KindQUIC:
		return "quic"
	case KindTCP:
		return "tcp"
	default:
		return "unknown"
	}
}

// Stream is one reliable, ordered, bidirectional byte stream on a Conn.
//
// Close ends this side's writes and stops reading, as a finished QUIC stream
// does: bytes already written still arrive. CloseWrite ends only the writes,
// so the peer reads io.EOF and can still answer. Abort resets both directions
// at once and drops any unsent bytes.
type Stream interface {
	io.Reader
	io.Writer
	CloseWrite() error
	Close() error
	Abort(code uint64)
	SetReadDeadline(t time.Time) error
	SetWriteDeadline(t time.Time) error
	// ID is unique per Conn and stable for the stream's life.
	ID() uint64
}

// Conn is one connection between a client and a server.
type Conn interface {
	// OpenStream opens a new bidirectional stream. The peer sees it only once
	// this side writes to it.
	OpenStream(ctx context.Context) (Stream, error)
	// AcceptStream waits for a stream the peer opened.
	AcceptStream(ctx context.Context) (Stream, error)

	// SendDatagram sends one message that may be lost or reordered. Over TCP
	// it is delivered reliably but may still be dropped when the peer's queue
	// is full.
	SendDatagram(b []byte) error
	// ReceiveDatagram waits for the next datagram.
	ReceiveDatagram(ctx context.Context) ([]byte, error)
	// NativeDatagrams reports whether datagrams are unreliable QUIC datagrams.
	// False means they ride the ordered TCP stream, with head-of-line blocking.
	NativeDatagrams() bool

	// Kind names the carrier.
	Kind() Kind
	// HandshakeComplete is closed once the TLS handshake is complete. On a
	// server, data that arrives before it may be 0-RTT data, which an attacker
	// can replay.
	HandshakeComplete() <-chan struct{}
	// Used0RTT reports whether the client sent 0-RTT data that the server
	// accepted. Valid once HandshakeComplete is closed.
	Used0RTT() bool
	// ExportKeyingMaterial returns TLS exporter output (RFC 8446 section 7.5)
	// for this connection. It is unique per connection and known only to its
	// two ends. Valid once HandshakeComplete is closed.
	ExportKeyingMaterial(label string, context []byte, length int) ([]byte, error)
	// RTT is the smoothed round trip time, queueing included, or zero before
	// the first sample. The TCP carrier samples it only while data flows.
	RTT() time.Duration
	// RTTStats returns the lowest, the smoothed and the latest round trip
	// time. Each is zero before the first sample.
	RTTStats() RTTStats

	LocalAddr() net.Addr
	RemoteAddr() net.Addr
	// Context is cancelled when the connection closes.
	Context() context.Context
	// CloseWithError closes the connection and tells the peer the code and the
	// message.
	CloseWithError(code uint64, msg string) error
}

// LossReporter is implemented by a QUIC Conn. LossStats returns the packets
// the connection sent and the packets it declared lost, both since it opened.
// A TCP Conn hides its losses in the kernel, so it does not implement it.
type LossReporter interface {
	LossStats() (sent, lost uint64)
}

// EarlyRetrier is a client connection that can continue after
// ErrEarlyRejected. RetryAfterEarlyReject waits for the TLS handshake and
// makes the connection usable again. The caller must send again all that it
// sent before.
type EarlyRetrier interface {
	RetryAfterEarlyReject(ctx context.Context) error
}

// RTTStats are round trip times of a connection, queueing included.
type RTTStats struct {
	Min, Smoothed, Latest time.Duration
	// Every is the time between two samples while bulk data flows, or zero
	// when the carrier takes a sample from each ack. The TCP carrier sends
	// its next ping when the pong comes back, if the round trip is at least
	// 5 ms, so there it is about one round trip. On a faster path it pings
	// every 200 ms.
	Every time.Duration
	// Waiting is how long the TCP carrier's ping has been out with no answer.
	// The round trip is at least that long now. It is zero on QUIC.
	Waiting time.Duration
	// Sent and Lost count the packets this end sent and declared lost. Both
	// are zero on TCP.
	Sent, Lost uint64
}

// Migrator is implemented by a client QUIC Conn. Migrate moves the
// connection to a new local UDP socket, as after a network change, without a
// new handshake. It fails when the peer does not allow migration or the new
// path does not answer.
type Migrator interface {
	Migrate(ctx context.Context) error
}

// Cause returns why c closed, as a *CloseError when it closed with a code,
// or nil while it is open.
func Cause(c Conn) error {
	select {
	case <-c.Context().Done():
	default:
		return nil
	}
	if q, ok := c.(*quicConn); ok {
		return mapQUICErr(context.Cause(q.c.Context()))
	}
	return context.Cause(c.Context())
}

// CloseError is the error a Conn returns once the peer closed it with a code.
type CloseError struct {
	Code   uint64
	Reason string
	Remote bool
}

// Is reports a connection that the server closed because it was busy as
// ErrDialRefused.
func (e *CloseError) Is(target error) bool {
	return target == ErrDialRefused && e.Remote && (e.Code == CodeBusy || e.Reason == busyReason)
}

func (e *CloseError) Error() string {
	who := "local"
	if e.Remote {
		who = "peer"
	}
	if e.Reason == "" {
		return "trp: connection closed by " + who
	}
	return "trp: connection closed by " + who + ": " + e.Reason
}

var (
	// ErrPinMismatch reports a server key that is not the pinned key.
	ErrPinMismatch = errors.New("trp: the server key does not match the pin")
	// ErrALPN reports a server that did not agree to tuios/1.
	ErrALPN = errors.New("trp: the server did not agree to protocol tuios/1")
	// ErrClosed reports use of a closed connection or stream.
	ErrClosed = errors.New("trp: closed")
	// ErrStreamReset reports a stream the peer aborted.
	ErrStreamReset = errors.New("trp: the peer reset the stream")
	// ErrEarlyRejected reports that the server refused the 0-RTT data of the
	// client, for example because it started again and lost its ticket keys.
	// Every stream opened so far is gone. See EarlyRetrier.
	ErrEarlyRejected = errors.New("trp: the server refused the 0-RTT data")
	// ErrTooManyStreams reports a stream refused because the peer holds the
	// most it may open.
	ErrTooManyStreams = errors.New("trp: too many open streams")
)

// Limits shared by both carriers.
const (
	// MaxStreams is the most streams one peer may hold open at once.
	MaxStreams = 256
	// IdleTimeout closes a connection that heard nothing for this long. The
	// session heartbeat runs well inside it.
	IdleTimeout = 60 * time.Second
	// KeepAlive is how often QUIC sends a PING on an idle connection.
	KeepAlive = 15 * time.Second
)
