package tailnet

import (
	"cmp"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/transport"
)

func (n *Node) up(ctx context.Context) (*running, error) {
	for {
		n.mu.Lock()
		run, st, moved := n.run, n.st, n.moved
		n.mu.Unlock()
		switch st.Phase {
		case On:
			if run != nil {
				return run, nil
			}
		case Starting:
		default:
			return nil, errOff
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("the tailnet is not up yet: %w", ctx.Err())
		case <-moved:
		}
	}
}

func (n *Node) resolve(run *running, addr string) (netip.AddrPort, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return netip.AddrPort{}, err
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, err
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return netip.AddrPortFrom(ip.Unmap(), uint16(p)), nil
	}
	n.mu.Lock()
	ip, ok := run.names[strings.ToLower(strings.TrimSuffix(host, "."))]
	n.mu.Unlock()
	if !ok {
		return netip.AddrPort{}, &net.DNSError{Err: "no such machine in the tailnet", Name: host, IsNotFound: true}
	}
	return netip.AddrPortFrom(ip, uint16(p)), nil
}

// DialContext opens a TCP connection to a machine of the tailnet, by its
// address or its name there. It waits for a node that is on its way.
func (n *Node) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	run, err := n.up(ctx)
	if err != nil {
		return nil, err
	}
	to, err := n.resolve(run, addr)
	if err != nil {
		return nil, err
	}
	return run.srv.Dial(ctx, network, to.String())
}

// ListenPacket opens a UDP socket of this device in the tailnet, to talk to
// addr.
func (n *Node) ListenPacket(ctx context.Context, addr string) (net.PacketConn, net.Addr, error) {
	run, err := n.up(ctx)
	if err != nil {
		return nil, nil, err
	}
	to, err := n.resolve(run, addr)
	if err != nil {
		return nil, nil, err
	}
	own, own6 := run.srv.TailscaleIPs()
	if to.Addr().Is6() {
		own = own6
	}
	pc, err := run.srv.ListenPacket("udp", netip.AddrPortFrom(own, 0).String())
	if err != nil {
		return nil, nil, err
	}
	return pc, net.UDPAddrFromAddrPort(to), nil
}

const pathKept = 3 * time.Second

// Relayed reports whether the packets to addr go through a relay of
// Tailscale now, because no direct path was found yet. known is false when
// the node has no path to it.
func (n *Node) Relayed(addr string) (relayed, known bool) {
	n.mu.Lock()
	run := n.run
	n.mu.Unlock()
	if run == nil {
		return false, false
	}
	to, err := n.resolve(run, addr)
	if err != nil {
		return false, false
	}
	n.pathMu.Lock()
	defer n.pathMu.Unlock()
	if time.Since(n.pathAt) > pathKept {
		n.pathAt = time.Now()
		go n.readPaths(run)
	}
	relayed, known = n.paths[to.Addr()]
	return relayed, known
}

func (n *Node) readPaths(run *running) {
	st, err := n.peers(run)
	if err != nil {
		return
	}
	paths := map[netip.Addr]bool{}
	for _, p := range st.Peer {
		if p.CurAddr == "" && p.Relay == "" && p.PeerRelay == "" {
			continue
		}
		for _, ip := range p.TailscaleIPs {
			paths[ip] = p.CurAddr == ""
		}
	}
	n.pathMu.Lock()
	changed := false
	for ip, relayed := range paths {
		if was, ok := n.paths[ip]; !ok || was != relayed {
			changed = true
		}
	}
	n.paths = paths
	n.pathMu.Unlock()
	if changed {
		n.mu.Lock()
		tell := n.changed
		n.mu.Unlock()
		tell()
	}
}

// Machine is a machine of the tailnet.
type Machine struct {
	// Name is its short name, and Host its full name in the tailnet.
	Name, Host string
	// Addr is its first IP address in the tailnet.
	Addr string
	// OS is its system, as Tailscale names it.
	OS string
	// Online is whether it is in the tailnet now.
	Online bool
	// Seen is when an offline machine was there last. Zero is not known.
	Seen time.Time
	// Tuios is whether a tuios server answered there.
	Tuios bool
}

const (
	askAtOnce = 8
	askWait   = 4 * time.Second
)

// Machines lists the computers of the tailnet, those that run tuios first.
// It asks each one that is online for a tuios server on port, so call it when
// the person looks at the list and not on a timer.
func (n *Node) Machines(ctx context.Context, port int) ([]Machine, error) {
	run, err := n.up(ctx)
	if err != nil {
		return nil, err
	}
	st, err := n.peers(run)
	if err != nil {
		return nil, err
	}
	var out []Machine
	for _, p := range st.Peer {
		ip, ok := address(p)
		if !ok || p.OS == "android" || p.OS == "iOS" || p.OS == "tvOS" {
			continue
		}
		m := Machine{Host: dnsName(p), Addr: ip.String(), OS: p.OS, Online: p.Online}
		m.Name, _, _ = strings.Cut(m.Host, ".")
		if !m.Online {
			m.Seen = p.LastSeen
		}
		out = append(out, m)
	}
	var asks sync.WaitGroup
	slots := make(chan struct{}, askAtOnce)
	for i := range out {
		if !out[i].Online {
			continue
		}
		asks.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i].Tuios = n.runsTuios(ctx, net.JoinHostPort(out[i].Host, strconv.Itoa(port)))
		})
	}
	asks.Wait()
	slices.SortFunc(out, func(a, b Machine) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

func rank(m Machine) int {
	switch {
	case m.Tuios:
		return 0
	case m.Online:
		return 1
	}
	return 2
}

func (n *Node) runsTuios(ctx context.Context, addr string) bool {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	nc, err := n.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer func() { _ = nc.Close() }()
	c := tls.Client(nc, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13, ServerName: "tuios", NextProtos: []string{transport.ALPN}})
	return c.HandshakeContext(ctx) == nil && c.ConnectionState().NegotiatedProtocol == transport.ALPN
}

// DialTRP opens a pinned connection through this node.
func (n *Node) DialTRP(ctx context.Context, d *transport.Dialer, addr string) (transport.Conn, error) {
	d.Net = n
	return d.Dial(ctx, addr)
}
