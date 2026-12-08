package transport

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/quic-go/quic-go"
)

// PacketHandshakeTimeout is how long a QUIC handshake on a PacketTransport
// may go with no answer. A relay path has a longer round trip than a direct
// one, and it may drop the first packets while it connects.
const PacketHandshakeTimeout = 10 * time.Second

func packetQUICConfig() *quic.Config {
	c := quicConfig()
	c.HandshakeIdleTimeout = PacketHandshakeTimeout
	c.DisablePathMTUDiscovery = true
	return c
}

// PacketTransport runs QUIC on a net.PacketConn that is not a UDP socket,
// such as the relay paths of tuios.dev/trp/reach. One PacketTransport owns
// the reads of its PacketConn, so open one for each PacketConn and dial all
// connections through it.
type PacketTransport struct {
	tr *quic.Transport
}

// NewPacketTransport starts QUIC on pc. Close stops it. It does not close
// pc.
func NewPacketTransport(pc net.PacketConn) *PacketTransport {
	return &PacketTransport{tr: &quic.Transport{Conn: pc}}
}

// Close ends every connection on the transport, with no notice to the
// peers, and stops reading pc.
func (t *PacketTransport) Close() error { return t.tr.Close() }

// DialPacket connects over QUIC on t to addr, an address of the
// PacketConn of t. It checks the server key against the pin as Dial does.
// It has no TCP fallback.
func (d *Dialer) DialPacket(ctx context.Context, t *PacketTransport, addr net.Addr) (Conn, error) {
	if d.Pin.IsZero() {
		return nil, errors.New("trp: the dialer has no server pin")
	}
	c, err := t.tr.DialEarly(ctx, addr, d.tlsConfig().Clone(), packetQUICConfig())
	if err != nil {
		return nil, err
	}
	return &quicConn{c: c}, nil
}

// ServePacket accepts QUIC connections on pc as well, and gives them to
// Accept with the others. Shutdown stops it. It does not close pc.
func (l *Listener) ServePacket(pc net.PacketConn) error {
	tr := &quic.Transport{Conn: pc}
	ql, err := tr.ListenEarly(l.id.serverTLS(), packetQUICConfig())
	if err != nil {
		_ = tr.Close()
		return err
	}
	l.pmu.Lock()
	select {
	case <-l.done:
		l.pmu.Unlock()
		_ = ql.Close()
		_ = tr.Close()
		return ErrClosed
	default:
	}
	l.packets = append(l.packets, packetListener{tr: tr, ql: ql})
	l.pmu.Unlock()
	l.wg.Go(func() {
		for {
			c, err := ql.Accept(context.Background())
			if err != nil {
				return
			}
			l.deliver(&quicConn{c: c})
		}
	})
	return nil
}

type packetListener struct {
	tr *quic.Transport
	ql *quic.EarlyListener
}
