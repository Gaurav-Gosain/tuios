// Package webpreview serves one web server of another machine to the web view
// of the app, and to nothing else. A Gateway listens on the loopback of this
// device and sends each request to one port through a dialer of the app's.
//
// Other apps on the device can connect to the gateway, and the page can try
// to use it to go elsewhere. So a request needs the gateway's own host name
// and a cookie that only Open's address gives, the page gets neither, and
// nothing in a request or an answer chooses where the gateway connects.
package webpreview

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Domain is the parent of each gateway's host name. Every name under
// localhost is the loopback of the device.
const Domain = "preview.localhost"

const (
	cookieName = "tuios_preview"
	entryPath  = "/.tuios-preview/"
	firstPort  = 20000
	ports      = 12000
	maxConns   = 64
	maxServer  = 12
	oldestView = 152
)

// Options are what a Gateway needs.
type Options struct {
	// Port is the port of the server on its machine. The server sees it in
	// the Host header, as in a browser on that machine.
	Port int
	// Key makes the host name. The same key gives the same name, so that a
	// page finds what it stored the last time. It must be a secret of the
	// app's for this server.
	Key []byte
	// Dial opens a connection to the server.
	Dial func(ctx context.Context) (net.Conn, error)
	// Wanted runs when Sites has a new one. It may be nil.
	Wanted func()
	// Answered runs after each connection the gateway made or did not make
	// to the server, with nil or the reason. It may be nil.
	Answered func(err error)
	// AllowAnyWebView skips the Android Chrome/152+ User-Agent gate for desktop
	// WebViews (WKWebView, WebKitGTK, WebView2) that do not report a Chrome
	// version string.
	AllowAnyWebView bool
}

// Gateway serves one web server to the app's web view.
type Gateway struct {
	o      Options
	host   string
	cookie string
	srv    *http.Server
	lns    []net.Listener
	tr     *http.Transport
	ctx    context.Context
	cancel context.CancelFunc

	lookup  func(ctx context.Context, host string) ([]netip.Addr, error)
	dialIP  func(ctx context.Context, to netip.AddrPort) (net.Conn, error)
	tunnels chan struct{}

	mu      sync.Mutex
	entry   string
	wanted  []Site
	allowed []string
}

// Start starts a gateway. Close ends it.
func Start(o Options) (*Gateway, error) {
	if o.Port < 1 || o.Port > 65535 || o.Dial == nil || len(o.Key) < 16 {
		return nil, errors.New("webpreview: a gateway needs a port, a key and a dialer")
	}
	sum := sha256.Sum256(o.Key)
	lns, port, err := listen(firstPort + (int(sum[30])<<8+int(sum[31]))%ports)
	if err != nil {
		return nil, err
	}
	name := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))
	g := &Gateway{o: o, cookie: rand.Text(), lns: lns, lookup: lookupSite, dialIP: dialIP, tunnels: make(chan struct{}, maxTunnels)}
	g.host = name + "." + Domain + ":" + strconv.Itoa(port)
	g.ctx, g.cancel = context.WithCancel(context.Background())
	g.tr = &http.Transport{
		DialContext:           func(ctx context.Context, _, _ string) (net.Conn, error) { return g.dial(ctx) },
		DisableCompression:    true,
		MaxConnsPerHost:       maxServer,
		MaxIdleConnsPerHost:   maxServer,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	}
	proxy := &httputil.ReverseProxy{Rewrite: g.rewrite, ModifyResponse: g.answer, Transport: finalOnly{g.tr}, FlushInterval: -1, ErrorHandler: fail}
	g.srv = &http.Server{
		Handler:           g.guard(proxy),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    64 << 10,
		BaseContext:       func(net.Listener) context.Context { return g.ctx },
	}
	slots := make(chan struct{}, maxConns)
	for _, ln := range lns {
		go func() { _ = g.srv.Serve(&capped{Listener: ln, slots: slots}) }()
	}
	return g, nil
}

func listen(port int) ([]net.Listener, int, error) {
	var err error
	for range 8 {
		var four, six net.Listener
		if four, err = net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port)); err != nil {
			port = 0
			continue
		}
		port = four.Addr().(*net.TCPAddr).Port
		six, err = net.Listen("tcp6", "[::1]:"+strconv.Itoa(port))
		if err == nil {
			return []net.Listener{four, six}, port, nil
		}
		if free, ferr := net.Listen("tcp6", "[::1]:0"); ferr != nil {
			return []net.Listener{four}, port, nil
		} else {
			_ = free.Close()
		}
		_ = four.Close()
		port = 0
	}
	return nil, 0, err
}

// Origin is the origin of the page in the web view.
func (g *Gateway) Origin() string { return "http://" + g.host }

// Open returns the address that shows path in the web view. The address works
// once.
func (g *Gateway) Open(path string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.entry = rand.Text()
	return g.Origin() + entryPath + g.entry + "?" + url.Values{"to": {localPath(path)}}.Encode()
}

// Path is the path of address, with its query and fragment, when it is a
// page of the gateway.
func (g *Gateway) Path(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, g.host) || u.User != nil {
		return "", false
	}
	if strings.HasPrefix(u.Path, entryPath) {
		return localPath(u.Query().Get("to")), true
	}
	return localPath((&url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery, Fragment: u.Fragment, RawFragment: u.RawFragment}).String()), true
}

// ServerPath is the path of address when it is a page of the server under
// the server's own name.
func (g *Gateway) ServerPath(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.User != nil || !g.isServer(u) {
		return "", false
	}
	u.Scheme, u.Host = "", ""
	return localPath(u.String()), true
}

// Close ends the gateway and each connection through it.
func (g *Gateway) Close() {
	g.cancel()
	for _, ln := range g.lns {
		_ = ln.Close()
	}
	_ = g.srv.Close()
	g.tr.CloseIdleConnections()
}

func localPath(p string) string {
	u, err := url.Parse(p)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") {
		return "/"
	}
	return p
}

type finalOnly struct{ http.RoundTripper }

func (t finalOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.RoundTripper.RoundTrip(r.WithContext(untraced{r.Context()}))
}

type untraced struct{ context.Context }

func (untraced) Value(any) any { return nil }

func (g *Gateway) dial(ctx context.Context) (net.Conn, error) {
	c, err := g.o.Dial(ctx)
	if err == nil && g.ctx.Err() != nil {
		_ = c.Close()
		return nil, g.ctx.Err()
	}
	if g.o.Answered != nil && g.ctx.Err() == nil && !errors.Is(err, context.Canceled) {
		g.o.Answered(err)
	}
	if err != nil {
		return nil, err
	}
	pc := &pageConn{Conn: c}
	pc.stop = context.AfterFunc(g.ctx, func() { _ = c.Close() })
	return pc, nil
}

type pageConn struct {
	net.Conn
	stop func() bool
}

func (c *pageConn) Close() error {
	c.stop()
	return c.Conn.Close()
}

func (g *Gateway) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hold(w.Header(), ownPolicy, nil)
		if r.Method == http.MethodConnect {
			g.tunnel(w, r)
			return
		}
		if !strings.EqualFold(r.Host, g.host) || r.URL.Host != "" {
			http.Error(w, "This address is not for you.", http.StatusForbidden)
			return
		}
		if token, ok := strings.CutPrefix(r.URL.Path, entryPath); ok && r.URL.Path != reportPath {
			g.enter(w, r, token)
			return
		}
		if !slices.ContainsFunc(r.CookiesNamed(cookieName), func(c *http.Cookie) bool {
			return subtle.ConstantTimeCompare([]byte(c.Value), []byte(g.cookie)) == 1
		}) {
			http.Error(w, "Open this page from the preview list.", http.StatusForbidden)
			return
		}
		if r.URL.Path == reportPath {
			g.report(w, r)
			return
		}
		if r.Header.Get("Service-Worker") != "" {
			http.Error(w, "A preview runs no service worker.", http.StatusForbidden)
			return
		}
		clear(w.Header())
		next.ServeHTTP(w, r)
	})
}

const ownPolicy = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

func hold(h http.Header, policy string, sites []string) {
	h.Add("Content-Security-Policy", policy)
	h.Set("Connection-Allowlist", allowlist(sites))
}

var viewVersion = regexp.MustCompile(`Chrome/(\d+)\.`)

func canHold(agent string) bool {
	m := viewVersion.FindStringSubmatch(agent)
	if m == nil {
		return false
	}
	n, err := strconv.Atoi(m[1])
	return err == nil && n >= oldestView
}

func (g *Gateway) enter(w http.ResponseWriter, r *http.Request, token string) {
	if !g.o.AllowAnyWebView && !canHold(r.UserAgent()) {
		note(w, http.StatusForbidden, "The web view of this phone is too old for a preview. Update Android System WebView in the Play Store. Then open the page again.")
		return
	}
	g.mu.Lock()
	ok := r.Method == http.MethodGet && g.entry != "" && subtle.ConstantTimeCompare([]byte(token), []byte(g.entry)) == 1
	if ok {
		g.entry = ""
	}
	g.mu.Unlock()
	if !ok {
		http.Error(w, "This address does not work any more.", http.StatusForbidden)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: g.cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Location", localPath(r.URL.Query().Get("to")))
	w.WriteHeader(http.StatusSeeOther)
}

func (g *Gateway) server() string { return "localhost:" + strconv.Itoa(g.o.Port) }

func (g *Gateway) rewrite(p *httputil.ProxyRequest) {
	p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "http", g.server(), g.server()
	h := p.Out.Header
	if strings.EqualFold(h.Get("Origin"), g.Origin()) {
		h.Set("Origin", "http://"+g.server())
	}
	if path, ok := g.Path(h.Get("Referer")); ok {
		h.Set("Referer", "http://"+g.server()+path)
	}
	cookies := p.In.Cookies()
	h.Del("Cookie")
	for _, c := range cookies {
		if c.Name != cookieName {
			p.Out.AddCookie(c)
		}
	}
}

var errElsewhere = errors.New("the page goes to an address that a preview does not open")

func (g *Gateway) answer(r *http.Response) error {
	h := r.Header
	if to := h.Get("Location"); to != "" {
		next, ok := g.location(to)
		if !ok {
			return errElsewhere
		}
		h.Set("Location", next)
	}
	for _, name := range hintHeaders {
		h.Del(name)
	}
	policies := h.Values("Content-Security-Policy")
	h.Del("Content-Security-Policy")
	for _, p := range policies {
		h.Add("Content-Security-Policy", reportDirective.ReplaceAllString(p, ""))
	}
	cookies := h.Values("Set-Cookie")
	h.Del("Set-Cookie")
	for _, c := range cookies {
		if name, _, _ := strings.Cut(c, "="); strings.EqualFold(strings.TrimSpace(name), cookieName) {
			continue
		}
		h.Add("Set-Cookie", cookieDomain.ReplaceAllString(c, ""))
	}
	sites := g.sites()
	hold(h, g.policy(sites), sites)
	return nil
}

var (
	cookieDomain    = regexp.MustCompile(`(?i);\s*domain\s*=[^;]*`)
	reportDirective = regexp.MustCompile(`(?i)\breport-(uri|to)\b[^;,]*`)
)

var hintHeaders = []string{
	"Alt-Svc", "Clear-Site-Data", "Connection-Allowlist-Report-Only", "Content-Security-Policy-Report-Only", "Link", "NEL", "Refresh", "Report-To",
	"Reporting-Endpoints", "Service-Worker-Allowed", "Speculation-Rules", "Strict-Transport-Security",
}

func (g *Gateway) policy(sites []string) string {
	other := ""
	for _, s := range sites {
		other += " https://" + s
	}
	return "default-src 'self' ws://" + g.host + other + " data: blob: 'unsafe-inline' 'unsafe-eval' 'wasm-unsafe-eval'; " +
		"frame-src 'self' data: blob:; worker-src 'self' data: blob:; object-src 'none'; base-uri 'self'; form-action 'self'; report-uri " + reportPath
}

func allowlist(sites []string) string {
	list := "(response-origin"
	for _, s := range sites {
		list += ` "https://` + s + `"`
	}
	return list + "); redirects=allow; webrtc=block"
}

func (g *Gateway) location(to string) (string, bool) {
	u, err := url.Parse(to)
	if err != nil || strings.ContainsAny(to, "\\\r\n\t") {
		return "", false
	}
	if u.Scheme == "" && u.Host == "" {
		return to, true
	}
	if (u.Scheme == "http" || u.Scheme == "") && u.User == nil && g.isServer(u) {
		u.Scheme, u.Host = "", ""
		if !strings.HasPrefix(u.Path, "/") {
			u.Path = "/" + u.Path
		}
		if strings.HasPrefix(u.Path, "//") {
			return "", false
		}
		return u.String(), true
	}
	return "", false
}

func (g *Gateway) isServer(u *url.URL) bool {
	if strings.EqualFold(u.Host, g.host) {
		return true
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	if port != strconv.Itoa(g.o.Port) {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return true
	}
	return false
}

func fail(w http.ResponseWriter, _ *http.Request, err error) {
	words := "The server does not answer."
	if errors.Is(err, errElsewhere) {
		words = "This page goes to another address. A preview does not open it."
	}
	clear(w.Header())
	hold(w.Header(), ownPolicy, nil)
	note(w, http.StatusBadGateway, words)
}

func note(w http.ResponseWriter, status int, words string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<!doctype html><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light dark"><body style="font:16px/1.4 system-ui;margin:32px 20px">`+words)
}

type capped struct {
	net.Listener
	slots chan struct{}
}

func (l *capped) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			return &slotConn{Conn: c, free: sync.OnceFunc(func() { <-l.slots })}, nil
		default:
			_ = c.Close()
		}
	}
}

type slotConn struct {
	net.Conn
	free func()
}

var bareAnswer = regexp.MustCompile(`^HTTP/1\.[01] [45]\d\d [^\r\n]*\r\nContent-Type: text/plain; charset=utf-8\r\nConnection: close\r\n\r\n`)

func (c *slotConn) Write(p []byte) (int, error) {
	if bareAnswer.Match(p[:min(len(p), 512)]) {
		_ = c.Close()
		return 0, net.ErrClosed
	}
	return c.Conn.Write(p)
}

func (c *slotConn) Close() error {
	c.free()
	return c.Conn.Close()
}
