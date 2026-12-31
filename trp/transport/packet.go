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
	return &quicConn{c: c, probe: newStallProbe(c)}, nil
}

// ServePacket accepts QUIC connections on pc as well, and gives them to
// Accept with the others. Shutdown stops it. It does not close pc.
//
// The addresses of pc are proved already, as those of a relay are. Its
// connections that have not proved an SSH key yet have places of their own, so
// a flood on pc takes none from the clients of the port.
func (l *Listener) ServePacket(pc net.PacketConn) error {
	g := newGate(packetPending, 0, nil)
	enter := func(ctx context.Context, info *quic.ClientInfo) (context.Context, error) {
		t := g.enter(info.RemoteAddr, false)
		if t == nil {
			return nil, errBusy
		}
		t.releaseOnClose(ctx)
		return context.WithValue(ctx, ticketKey{}, t), nil
	}
	tr := &quic.Transport{Conn: pc, ConnContext: enter, MaxTokenAge: time.Nanosecond}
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
	l.wg.Go(func() { l.acceptFrom(ql) })
	return nil
}

const packetPending = 64

type packetListener struct {
	tr *quic.Transport
	ql *quic.EarlyListener
}
