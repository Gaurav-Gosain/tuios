package webpreview

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

const sitePage = `<!doctype html><link rel="stylesheet" href="https://fonts.example.com/css"><body><script>
const out = [];
const img = (name, src) => new Promise((r) => { const e = new Image(); e.onload = () => { out.push(name); r(); }; e.onerror = r; e.src = src; });
onload = async () => {
  await img('picture', 'https://fonts.example.com/dot.svg');
  await img('other', 'https://other.example.com/dot.svg');
  await img('moved', 'https://fonts.example.com/moved');
  await img('port', 'http://localhost:PORT(near)/x');
  if (getComputedStyle(document.body).color === 'rgb(1, 2, 3)') out.push('style');
  await new Promise((r) => setTimeout(r, 300));
  await fetch('/done', {method: 'POST', body: out.join(' ')});
};
</script>`

// TestAPageGetsTheSitesThatThePersonAllows: in a real browser, the gateway
// hears which sites a page misses. After Allow, the page gets that site and no
// other, and a redirect of the site's leads nowhere. A name that leads to
// this device opens no connection.
func TestAPageGetsTheSitesThatThePersonAllows(t *testing.T) {
	near := startProbes(t, []string{"near"})
	cdn := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/css":
			w.Header().Set("Content-Type", "text/css")
			_, _ = io.WriteString(w, "body{color:rgb(1,2,3)}")
		case "/moved":
			http.Redirect(w, req, near.fill("https://127.0.0.1:PORT(near)/x"), http.StatusFound)
		default:
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`)
		}
	}))
	defer cdn.Close()
	done := make(chan string, 1)
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/done" {
			b, _ := io.ReadAll(req.Body)
			done <- string(b)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, near.fill(sitePage))
	})
	var dialled atomic.Int32
	at := netip.MustParseAddr("93.184.215.14")
	r.g.lookup = func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{at}, nil }
	r.g.dialIP = func(ctx context.Context, _ netip.AddrPort) (net.Conn, error) {
		dialled.Add(1)
		return new(net.Dialer).DialContext(ctx, "tcp", cdn.Listener.Addr().String())
	}
	open := func() string {
		return browse(t, r.g.Open("/"), done, append(held(r.g), "--ignore-certificate-errors")...)
	}
	if got := open(); got != "" || dialled.Load() != 0 {
		t.Errorf("before Allow the page got %q over %d connections", got, dialled.Load())
	}
	want := []Site{{"fonts.example.com", true}, {"other.example.com", true}, {near.fill("localhost:PORT(near)"), false}}
	if got := r.g.Sites(); !slices.Equal(got, want) {
		t.Errorf("the page missed %v, want %v", got, want)
	}
	r.g.Allow("fonts.example.com")
	if got := open(); got != "picture style" || dialled.Load() == 0 {
		t.Errorf("after Allow the page got %q over %d connections", got, dialled.Load())
	}
	at = netip.MustParseAddr("127.0.0.1")
	dialled.Store(0)
	if got := open(); got != "" || dialled.Load() != 0 {
		t.Errorf("a name of this device gave the page %q over %d connections", got, dialled.Load())
	}
	if got := near.taken(); len(got) != 0 {
		t.Error("the page reached a port of this device")
	}
}

// TestTheTunnelOpensOnlyAllowedSites: any app of the device can ask the
// gateway for a tunnel, and gets no more than the page.
func TestTheTunnelOpensOnlyAllowedSites(t *testing.T) {
	r := start(t, hello)
	var dialled atomic.Int32
	r.g.dialIP = func(context.Context, netip.AddrPort) (net.Conn, error) {
		dialled.Add(1)
		return nil, errors.New("no")
	}
	r.g.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("::1")}, nil
	}
	r.g.Allow("fonts.example.com", "127.0.0.1", "router.local", "a.example/x", "*.example.com", "x.example;script-src")
	if got := r.g.sites(); !slices.Equal(got, []string{"fonts.example.com"}) {
		t.Errorf("the allowed sites are %q", got)
	}
	for to, want := range map[string]int{
		"fonts.example.com:443": http.StatusBadGateway,
		"fonts.example.com:80":  http.StatusForbidden,
		"other.example.com:443": http.StatusForbidden,
		"127.0.0.1:443":         http.StatusForbidden,
		r.g.host:                http.StatusForbidden,
	} {
		if res := r.raw(t, "CONNECT "+to+" HTTP/1.1\r\nHost: "+to+"\r\n\r\n"); res.StatusCode != want {
			t.Errorf("%s: %s", to, res.Status)
		}
	}
	if dialled.Load() != 0 {
		t.Errorf("the gateway made %d connections", dialled.Load())
	}
}

// TestOnlyPublicAddresses: no address of the device or of a network around it
// counts as the internet.
func TestOnlyPublicAddresses(t *testing.T) {
	for _, bad := range []string{
		"127.0.0.1", "0.0.0.0", "10.0.0.1", "172.16.0.1", "192.168.0.1", "169.254.169.254", "100.100.1.1", "192.0.0.8", "198.18.0.1", "224.0.0.1", "255.255.255.255",
		"::", "::1", "fe80::1", "fe80::1%eth0", "fd00::1", "ff02::1", "fec0::1", "64:ff9b::7f00:1", "64:ff9b::c0a8:1", "64:ff9b:1::1", "2002:7f00:1::1", "2001::1", "::ffff:7f00:1",
	} {
		if public(netip.MustParseAddr(bad)) {
			t.Errorf("%s counts as public", bad)
		}
	}
	for _, good := range []string{"93.184.215.14", "2606:2800:21f:cb07:6820:80da:af6b:8b2c", "64:ff9b::5db8:d70e"} {
		if !public(netip.MustParseAddr(good)) {
			t.Errorf("%s does not count as public", good)
		}
	}
	own, near, far := netip.MustParseAddr("2a02:8108:1:200::5"), netip.MustParseAddr("2a02:8108:1:2ff::1"), netip.MustParseAddr("2a00:1450:4001::1")
	if !sameNetwork(own, near) || sameNetwork(own, far) {
		t.Error("a neighbour with a public address is not told from a site")
	}
}

// TestAReportGivesOnlyNames: the page can send any report. It adds a name to
// the list at most, and never one that leads elsewhere.
func TestAReportGivesOnlyNames(t *testing.T) {
	r := start(t, hello)
	c := r.entered(t)
	send := func(blocked, kind string) {
		res, err := c.Post(r.g.Origin()+reportPath, "application/csp-report", strings.NewReader(`{"csp-report":{"blocked-uri":"`+blocked+`","effective-directive":"`+kind+`"}}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	for blocked, kind := range map[string]string{
		"inline": "script-src", "data": "img-src", "%zz": "img-src", "https://": "img-src",
		"http://a.example/": "img-src", "https://b.example/": "frame-src", "https://10.0.0.1/": "img-src",
		"https://ok.example:443/x?y": "font-src", "https://evil.example:8443/": "img-src", "https://a b.example/": "img-src",
	} {
		send(blocked, kind)
	}
	var can []string
	for _, s := range r.g.Sites() {
		if s.Can {
			can = append(can, s.Host)
		}
	}
	if !slices.Equal(can, []string{"ok.example"}) {
		t.Errorf("the page can ask for %q", can)
	}
	for range 2 * maxSites {
		send("https://"+strings.ToLower(rand.Text())+".example/", "img-src")
	}
	if n := len(r.g.Sites()); n != maxSites {
		t.Errorf("the page filled the list with %d names", n)
	}
	if r.got.Load() != 0 {
		t.Error("a report reached the server")
	}
}

// TestNoEarlyAnswerPasses: an answer before the last one skips the checks of
// the headers, so the gateway sends none.
func TestNoEarlyAnswerPasses(t *testing.T) {
	r := start(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Link", "<https://127.0.0.1:9/>; rel=preconnect")
		w.WriteHeader(http.StatusEarlyHints)
		_, _ = io.WriteString(w, "hello")
	})
	if res := r.raw(t, "GET / HTTP/1.1\r\nHost: "+r.g.host+"\r\nCookie: "+cookieName+"="+r.g.cookie+"\r\n\r\n"); res.StatusCode != http.StatusOK || res.Header.Get("Link") != "" {
		t.Errorf("the first answer is %s with Link %q", res.Status, res.Header.Get("Link"))
	}
}

// TestAnOldWebViewGetsNoPage: a web view that does not know
// Connection-Allowlist leaves WebRTC to the page, so it gets the reason.
func TestAnOldWebViewGetsNoPage(t *testing.T) {
	r := start(t, hello)
	for agent, want := range map[string]bool{
		"": false, "curl/8": false, "Mozilla/5.0 Chrome/151.0.0.0 Mobile": false, "Mozilla/5.0 Chrome/152.0.0.0 Mobile": true, "HeadlessChrome/159.0.0.0": true,
	} {
		res := r.raw(t, "GET "+strings.TrimPrefix(r.g.Open("/"), r.g.Origin())+" HTTP/1.1\r\nHost: "+r.g.host+"\r\nUser-Agent: "+agent+"\r\n\r\n")
		if got := res.Header.Get("Set-Cookie") != ""; got != want {
			t.Errorf("%q gets in: %v", agent, got)
		}
	}
}
