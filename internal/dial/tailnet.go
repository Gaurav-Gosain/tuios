package dial

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"

	"tuios.dev/trp/transport"
)

// Tailnet is a Tailscale network that runs inside the app, so an address of
// the tailnet answers with no VPN on the device. A place in the tailnet is an
// address and never a right: the pin, the host key and the device's key are
// checked as on any other way.
type Tailnet interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
	DialTRP(ctx context.Context, d *transport.Dialer, addr string) (transport.Conn, error)
	// On reports whether the app is signed in to a tailnet. A connection
	// waits for a tailnet that is on and not up yet.
	On() bool
}

const inside = "tailscale://"

// Inside returns the address of a way, and whether the way goes through the
// tailnet inside the app.
func Inside(w string) (addr string, in bool) { return strings.CutPrefix(w, inside) }

// Ways lists the ways to a machine with the addresses addrs, the best first.
// An address of a tailnet gives two ways while t is on: through t, and
// through a Tailscale that the device itself may run.
func Ways(addrs []string, t Tailnet) []string {
	on := t != nil && t.On()
	system := on && slices.ContainsFunc(addrs, OnTailnet) && onSystemTailnet()
	var out []string
	for _, a := range addrs {
		switch {
		case !on || !OnTailnet(a):
			out = append(out, a)
		case system:
			out = append(out, a, inside+a)
		default:
			out = append(out, inside+a, a)
		}
	}
	return out
}

// Connect opens a TCP connection along a way of Ways.
func Connect(ctx context.Context, d net.Dialer, t Tailnet, w string) (net.Conn, error) {
	addr, in := Inside(w)
	if !in {
		return d.DialContext(ctx, "tcp", addr)
	}
	if d.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.Timeout)
		defer cancel()
	}
	return t.DialContext(ctx, "tcp", addr)
}

func onSystemTailnet() bool {
	c, err := net.Dial("udp", "100.100.100.100:9")
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	ap, err := netip.ParseAddrPort(c.LocalAddr().String())
	return err == nil && tailnetRange.Contains(ap.Addr().Unmap())
}
