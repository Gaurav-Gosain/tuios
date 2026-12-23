package webpreview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	reportPath = "/.tuios-preview/report"
	reportSize = 64 << 10
	maxSites   = 16
	maxTunnels = 32
	siteDial   = 15 * time.Second
)

// Site is an address outside the server that the page tried to load from.
type Site struct {
	// Host is its name, with the port when that is not the usual one.
	Host string
	// Can is set when Allow opens it: a site of the internet over https.
	Can bool
}

// Sites are the addresses that the page tried to load from and did not get,
// in the order of the first try.
func (g *Gateway) Sites() []Site {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.wanted)
}

// Allow lets the page load from hosts, until the gateway closes. A page that
// is open needs a reload. Each connection goes through the gateway, which
// makes it only to a public address of the internet.
func (g *Gateway) Allow(hosts ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, h := range hosts {
		if siteName(h) && len(g.allowed) < maxSites && !slices.Contains(g.allowed, h) {
			g.allowed = append(g.allowed, h)
		}
	}
	g.wanted = slices.DeleteFunc(g.wanted, func(s Site) bool { return slices.Contains(g.allowed, s.Host) })
}

// Proxy is the address of the proxy that the web view must use for each
// address but Origin. It refuses all but the sites of Allow.
func (g *Gateway) Proxy() string { return g.lns[0].Addr().String() }

func (g *Gateway) sites() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.allowed)
}

var siteLabels = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

func siteName(h string) bool {
	if len(h) > 100 || !siteLabels.MatchString(h) {
		return false
	}
	for _, end := range []string{".localhost", ".local", ".internal", ".lan", ".home", ".arpa"} {
		if strings.HasSuffix(h, end) {
			return false
		}
	}
	return true
}

func (g *Gateway) report(w http.ResponseWriter, r *http.Request) {
	defer w.WriteHeader(http.StatusNoContent)
	var said struct {
		Report struct {
			Blocked   string `json:"blocked-uri"`
			Directive string `json:"effective-directive"`
			Violated  string `json:"violated-directive"`
		} `json:"csp-report"`
	}
	if r.Method != http.MethodPost || r.Header.Get("Sec-Fetch-Dest") != "report" || json.NewDecoder(io.LimitReader(r.Body, reportSize)).Decode(&said) != nil {
		return
	}
	u, err := url.Parse(said.Report.Blocked)
	if err != nil || u.Host == "" || len(u.Host) > 100 {
		return
	}
	kind, _, _ := strings.Cut(said.Report.Directive+" "+said.Report.Violated, " ")
	s := Site{Host: strings.TrimSuffix(strings.ToLower(u.Host), ":443")}
	s.Can = u.Scheme == "https" && siteName(s.Host) && !strings.HasPrefix(kind, "frame-") && !strings.HasPrefix(kind, "worker-") &&
		!strings.HasPrefix(kind, "object-") && !strings.HasPrefix(kind, "form-") && !strings.HasPrefix(kind, "base-")
	g.mu.Lock()
	i := slices.IndexFunc(g.wanted, func(x Site) bool { return x.Host == s.Host })
	news := true
	switch {
	case slices.Contains(g.allowed, s.Host):
		news = false
	case i < 0 && g.count(s.Can) < maxSites:
		g.wanted = append(g.wanted, s)
	case i >= 0 && s.Can && !g.wanted[i].Can:
		g.wanted[i].Can = true
	default:
		news = false
	}
	g.mu.Unlock()
	if news && g.o.Wanted != nil {
		g.o.Wanted()
	}
}

func (g *Gateway) count(can bool) int {
	n := 0
	for _, s := range g.wanted {
		if s.Can == can {
			n++
		}
	}
	return n
}

var errNotPublic = errors.New("the address is not one of the internet")

func (g *Gateway) tunnel(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != "443" || !slices.Contains(g.sites(), strings.ToLower(host)) {
		http.Error(w, "A preview does not open this address.", http.StatusForbidden)
		return
	}
	select {
	case g.tunnels <- struct{}{}:
		defer func() { <-g.tunnels }()
	default:
		http.Error(w, "The page has too many connections.", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), siteDial)
	far, err := g.dialSite(ctx, host)
	cancel()
	if err != nil {
		http.Error(w, "The site does not answer.", http.StatusBadGateway)
		return
	}
	defer func() { _ = far.Close() }()
	near, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = near.Close() }()
	defer context.AfterFunc(g.ctx, func() { _, _ = near.Close(), far.Close() })()
	_ = near.SetDeadline(time.Time{})
	if _, err := io.WriteString(near, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(far, buf)
		_ = far.Close()
	}()
	_, _ = io.Copy(near, far)
}

func (g *Gateway) dialSite(ctx context.Context, host string) (net.Conn, error) {
	ips, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	err = errNotPublic
	for _, ip := range ips {
		if ip = ip.Unmap(); !public(ip) || beside(ctx, ip) {
			continue
		}
		var c net.Conn
		if c, err = g.dialIP(ctx, netip.AddrPortFrom(ip, 443)); err == nil {
			return c, nil
		}
	}
	return nil, err
}

func lookupSite(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
}

func dialIP(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	d := net.Dialer{Timeout: siteDial / 3}
	return d.DialContext(ctx, "tcp", to.String())
}

var notPublic = func() (out []netip.Prefix) {
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

var (
	global6 = netip.MustParsePrefix("2000::/3")
	special = []netip.Prefix{netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20")}
	nat64   = netip.MustParsePrefix("64:ff9b::/96")
)

func public(ip netip.Addr) bool {
	in := func(p netip.Prefix) bool { return p.Contains(ip) }
	if ip.Zone() != "" {
		return false
	}
	if nat64.Contains(ip) {
		b := ip.As16()
		return public(netip.AddrFrom4([4]byte(b[12:])))
	}
	if ip.Is4() {
		return ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(notPublic, in)
	}
	return global6.Contains(ip) && !slices.ContainsFunc(special, in)
}

func beside(ctx context.Context, ip netip.Addr) bool {
	c, err := new(net.Dialer).DialContext(ctx, "udp", netip.AddrPortFrom(ip, 443).String())
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	own, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok {
		return true
	}
	return sameNetwork(own.AddrPort().Addr().Unmap(), ip)
}

func sameNetwork(own, ip netip.Addr) bool {
	bits := 24
	if ip.Is6() {
		bits = 48
	}
	p, err := own.Prefix(bits)
	return err == nil && p.Contains(ip)
}
