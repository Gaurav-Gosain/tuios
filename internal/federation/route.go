package federation

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// How Tailscale carries packets to a machine: Route.Via.
const (
	RouteDirect    = "direct"
	RouteRelay     = "relay"
	RoutePeerRelay = "peer_relay"
)

const (
	routeAskEvery   = 30 * time.Second
	routeRetryAfter = 5 * time.Minute
	routeFresh      = 2 * time.Minute
	routeAskLimit   = 5 * time.Second
)

var tailnetPrefixes = [...]netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
}

// Route is how Tailscale carries packets to a machine, in Tailscale's own
// words. There is no Route for a machine that is not reached on its Tailscale
// address, and none while Tailscale does not say.
type Route struct {
	// Via is RouteDirect, RouteRelay or RoutePeerRelay.
	Via string `json:"via"`
	// Relay is the region code of the relay, or the address of the peer relay.
	Relay string `json:"relay,omitempty"`
	// Addr is the address a direct path goes to.
	Addr string `json:"addr,omitempty"`
	// AskedAt is when Tailscale said it, in Unix seconds.
	AskedAt int64 `json:"asked_at,omitempty"`
}

// Relayed reports whether a relay carries the packets. It is false for nil.
func (r *Route) Relayed() bool {
	return r != nil && (r.Via == RouteRelay || r.Via == RoutePeerRelay)
}

// RelaySentence says that the link to host uses a relay. via is the
// Via of its Route.
func RelaySentence(host, via string) string {
	what := "a Tailscale relay"
	if via == RoutePeerRelay {
		what = "a Tailscale peer relay"
	}
	return "The link to " + host + " uses " + what + ". A direct path is faster."
}

// RelayAdvice says what the person can do about RelaySentence.
func RelayAdvice(host string) string {
	return "Run 'tuios hosts test " + host + "' to find out why."
}

type routeBook struct {
	mu     sync.Mutex
	at     time.Time
	failed bool
	peers  map[netip.Addr]Route
	hosts  map[string][]netip.Addr
	asking chan struct{}
}

// Route returns how Tailscale carries packets to host, from the last answer to
// AskRoutes. It asks nothing. It is nil when the answer is older than two
// minutes, and when Tailscale did not name the machine.
func (m *Manager) Route(host string) *Route {
	h, err := m.Table().Lookup(host)
	if err != nil {
		return nil
	}
	remote := m.trpRemote(h)
	b := &m.routes
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.at.IsZero() || m.opts.now().Sub(b.at) > routeFresh {
		return nil
	}
	addrs := b.hosts[sshConfigKey(h)]
	if h.Transport == TransportTRP {
		addrs = remote
	}
	r := routeTo(b.peers, addrs)
	if r != nil {
		r.AskedAt = b.at.Unix()
	}
	return r
}

// AskRoutes asks Tailscale how it reaches the hosts that are up, and waits for
// the answer until ctx ends. A question that ctx leaves goes on, and Route
// has its answer later. It asks at most once in 30 seconds, and it asks
// nothing when no host is reached on a Tailscale address.
func (m *Manager) AskRoutes(ctx context.Context) {
	b := &m.routes
	b.mu.Lock()
	if b.asking == nil {
		wait := routeAskEvery
		if b.failed {
			wait = routeRetryAfter
		}
		if !b.at.IsZero() && m.opts.now().Sub(b.at) < wait {
			b.mu.Unlock()
			return
		}
		b.asking = make(chan struct{})
		go m.askRoutes(b.asking)
	}
	done := b.asking
	b.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (m *Manager) askRoutes(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), routeAskLimit)
	defer cancel()
	hosts, found := m.tailnetHosts(ctx)
	var peers map[netip.Addr]Route
	var err error
	socket, on := "", true
	if m.opts.Tailnet != nil {
		socket, on = m.opts.Tailnet()
	}
	if found && on {
		peers, err = tailnetRoutes(ctx, socket)
	}
	b := &m.routes
	b.mu.Lock()
	b.at, b.failed, b.peers, b.hosts, b.asking = m.opts.now(), err != nil, peers, hosts, nil
	b.mu.Unlock()
	close(done)
}

func (m *Manager) tailnetHosts(ctx context.Context) (hosts map[string][]netip.Addr, found bool) {
	hosts = map[string][]netip.Addr{}
	table := m.Table()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range table.Names() {
		h, err := table.Lookup(name)
		if err != nil {
			continue
		}
		if r, ok := m.Report(name); !ok || !r.Up() {
			continue
		}
		wg.Go(func() {
			addrs := m.trpRemote(h)
			if h.Transport != TransportTRP {
				addrs = sshAddrs(ctx, h)
			}
			mu.Lock()
			defer mu.Unlock()
			hosts[sshConfigKey(h)] = addrs
			found = found || allOnTailnet(addrs)
		})
	}
	wg.Wait()
	return hosts, found
}

func (m *Manager) trpRemote(h Host) []netip.Addr {
	if h.Transport != TransportTRP {
		return nil
	}
	p := m.Path(h.Name)
	if p == nil {
		return nil
	}
	ap, err := netip.ParseAddrPort(p.Remote)
	if err != nil {
		return nil
	}
	return []netip.Addr{ap.Addr().Unmap().WithZone("")}
}

func sshAddrs(ctx context.Context, h Host) []netip.Addr {
	c, ok := ReadSSHConfig(h)
	if !ok || proxied(c.Target.ProxyJump) || proxied(c.Target.ProxyCommand) {
		return nil
	}
	return machineAddrs(ctx, c.Target.HostName)
}

func proxied(v string) bool { return v != "" && !strings.EqualFold(v, "none") }

func machineAddrs(ctx context.Context, machine string) []netip.Addr {
	if machine == "" {
		return nil
	}
	if a, err := netip.ParseAddr(machine); err == nil {
		return []netip.Addr{a.Unmap().WithZone("")}
	}
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", machine)
	if err != nil {
		return nil
	}
	for i, a := range found {
		found[i] = a.Unmap().WithZone("")
	}
	return found
}

func allOnTailnet(addrs []netip.Addr) bool {
	for _, a := range addrs {
		if !tailnetPrefixes[0].Contains(a) && !tailnetPrefixes[1].Contains(a) {
			return false
		}
	}
	return len(addrs) > 0
}

func routeTo(peers map[netip.Addr]Route, addrs []netip.Addr) *Route {
	if len(addrs) == 0 {
		return nil
	}
	first, ok := peers[addrs[0]]
	if !ok {
		return nil
	}
	for _, a := range addrs[1:] {
		if r, ok := peers[a]; !ok || r != first {
			return nil
		}
	}
	return &first
}

// NetCheck is what Tailscale measured on the network of this machine.
type NetCheck struct {
	// UDP reports whether UDP works.
	UDP bool `json:"udp"`
	// HardNAT reports whether the router uses a new port for each address
	// that this machine talks to.
	HardNAT bool `json:"hard_nat"`
	// PortMapping reports whether the router answers UPnP, NAT-PMP or PCP.
	PortMapping bool `json:"port_mapping"`
}

// RouteCheck is the answer of CheckRoute.
type RouteCheck struct {
	Route
	// Network is nil for a direct path, and when the check did not run.
	Network *NetCheck `json:"network,omitempty"`
}

// FindRoute asks Tailscale how it reaches h now. machine is the name or
// address that a TRP link dials, or empty to take the one that ssh dials. It
// is nil when h is not reached on a Tailscale address or Tailscale does not
// say.
func FindRoute(ctx context.Context, h Host, machine, socket string) *Route {
	r, _ := findRoute(ctx, h, machine, socket)
	return r
}

func findRoute(ctx context.Context, h Host, machine, socket string) (*Route, []netip.Addr) {
	var addrs []netip.Addr
	if machine != "" {
		addrs = machineAddrs(ctx, machine)
	} else {
		addrs = sshAddrs(ctx, h)
	}
	if !allOnTailnet(addrs) {
		return nil, nil
	}
	peers, err := tailnetRoutes(ctx, socket)
	if err != nil {
		return nil, nil
	}
	return routeTo(peers, addrs), addrs
}

// CheckRoute gives Tailscale some seconds to make a direct path to h. It also
// has Tailscale check the network of this machine. The arguments are those of
// FindRoute. It changes nothing on either machine.
func CheckRoute(ctx context.Context, h Host, machine, socket string) *RouteCheck {
	r, addrs := findRoute(ctx, h, machine, socket)
	if r == nil {
		return nil
	}
	if !r.Relayed() {
		return &RouteCheck{Route: *r}
	}
	var network *NetCheck
	var wg sync.WaitGroup
	wg.Go(func() { tailnetPing(ctx, socket, addrs[0]) })
	wg.Go(func() { network = tailnetNetCheck(ctx, socket) })
	wg.Wait()
	if r = FindRoute(ctx, h, machine, socket); r == nil {
		return nil
	}
	if !r.Relayed() {
		network = nil
	}
	return &RouteCheck{Route: *r, Network: network}
}

// Advice says what the person can do to get a direct path to host, one line
// for each step. It is empty for a direct path.
func (c *RouteCheck) Advice(host string) []string {
	if c == nil || !c.Relayed() {
		return nil
	}
	switch n := c.Network; {
	case n == nil:
		return []string{
			"The check of this machine's network did not finish.",
			"Run 'tailscale netcheck' on both machines.",
		}
	case !n.UDP:
		return []string{
			"UDP does not work on the network of this machine. A direct path needs UDP.",
			"Allow UDP on this network, or use another network.",
		}
	case n.HardNAT && !n.PortMapping:
		return []string{
			"The router of this machine uses a new port for each address.",
			"This can stop a direct path.",
			"Turn on UPnP or NAT-PMP on the router.",
		}
	}
	return []string{
		"The check of this machine's network found no problem.",
		"Run 'tailscale netcheck' on " + host + ".",
		"UDP: false or MappingVariesByDestIP: true there can stop a direct path.",
		"Make sure that the firewalls of both machines allow UDP port 41641.",
	}
}
