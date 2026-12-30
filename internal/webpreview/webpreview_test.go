package webpreview

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type rig struct {
	g       *Gateway
	dev     *httptest.Server
	port    int
	got     atomic.Int32
	last    atomic.Pointer[http.Request]
	dialled atomic.Int32
	asked   chan struct{}
}

func key(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func start(t *testing.T, h http.HandlerFunc) *rig {
	t.Helper()
	r := &rig{asked: make(chan struct{}, 1)}
	r.dev = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.got.Add(1)
		select {
		case r.asked <- struct{}{}:
		default:
		}
		r.last.Store(req.Clone(context.Background()))
		h(w, req)
	}))
	t.Cleanup(r.dev.Close)
	r.port = r.dev.Listener.Addr().(*net.TCPAddr).Port
	g, err := Start(Options{Port: r.port, Key: key(t.Name()), Dial: func(ctx context.Context) (net.Conn, error) {
		r.dialled.Add(1)
		return new(net.Dialer).DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(r.port))
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	r.g = g
	return r
}

func hello(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }

func (r *rig) addr() string { return "127.0.0.1:" + r.g.host[strings.LastIndexByte(r.g.host, ':')+1:] }

func (r *rig) client(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", r.addr())
	}}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Jar: jar, Transport: webView{tr}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type webView struct{ *http.Transport }

func (v webView) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 16; K) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/152.0.0.0 Mobile Safari/537.36")
	return v.Transport.RoundTrip(req)
}

func (r *rig) entered(t *testing.T) *http.Client {
	t.Helper()
	c := r.client(t)
	res, err := c.Get(r.g.Open("/"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" {
		t.Fatalf("the first address gave %s to %q", res.Status, res.Header.Get("Location"))
	}
	return c
}

func (r *rig) raw(t *testing.T, text string) *http.Response {
	t.Helper()
	c, err := net.Dial("tcp", r.addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, text); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestOnlyTheWebViewGetsIn: another app on the device knows the port. It gets
// nothing without the host name and the cookie, and the address that gives
// the cookie works once. The server sees none of these requests.
func TestOnlyTheWebViewGetsIn(t *testing.T) {
	r := start(t, hello)
	entry := r.g.Open("/")
	cookie := "Cookie: " + cookieName + "=" + r.g.cookie + "\r\n"
	for name, text := range map[string]string{
		"no cookie":        "GET / HTTP/1.1\r\nHost: " + r.g.host + "\r\n\r\n",
		"a wrong cookie":   "GET / HTTP/1.1\r\nHost: " + r.g.host + "\r\nCookie: " + cookieName + "=x\r\n\r\n",
		"an IP host":       "GET / HTTP/1.1\r\nHost: " + r.addr() + "\r\n" + cookie + "\r\n",
		"localhost":        "GET / HTTP/1.1\r\nHost: " + strings.Replace(r.addr(), "127.0.0.1", "localhost", 1) + "\r\n" + cookie + "\r\n",
		"a rebound name":   "GET / HTTP/1.1\r\nHost: evil.example\r\n" + cookie + "\r\n",
		"a sibling name":   "GET / HTTP/1.1\r\nHost: x." + r.g.host + "\r\n" + cookie + "\r\n",
		"a proxy request":  "GET http://169.254.169.254/ HTTP/1.1\r\nHost: " + r.g.host + "\r\n" + cookie + "\r\n",
		"CONNECT":          "CONNECT 127.0.0.1:22 HTTP/1.1\r\nHost: " + r.g.host + "\r\n" + cookie + "\r\n",
		"a service worker": "GET /sw.js HTTP/1.1\r\nHost: " + r.g.host + "\r\nService-Worker: script\r\n" + cookie + "\r\n",
		"a guessed entry":  "GET " + entryPath + "x HTTP/1.1\r\nHost: " + r.g.host + "\r\n\r\n",
		"a posted entry":   "POST " + strings.TrimPrefix(entry, r.g.Origin()) + " HTTP/1.1\r\nHost: " + r.g.host + "\r\nContent-Length: 0\r\n\r\n",
	} {
		if res := r.raw(t, text); res.StatusCode != http.StatusForbidden || res.Header.Get("Set-Cookie") != "" {
			t.Errorf("%s: %s", name, res.Status)
		}
	}
	first := r.client(t)
	for i, want := range []int{http.StatusSeeOther, http.StatusForbidden} {
		res, err := first.Get(entry)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("use %d of the first address gave %s", i+1, res.Status)
		}
	}
	if r.got.Load() != 0 || r.dialled.Load() != 0 {
		t.Fatalf("%d refused requests reached the server over %d connections", r.got.Load(), r.dialled.Load())
	}
	res, err := first.Get(r.g.Origin() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(body) != "hello" {
		t.Fatalf("the web view got %s %q", res.Status, body)
	}
}

// TestTheServerSeesItsOwnName: a dev server that checks the Host or the
// Origin answers, and it never gets the cookie of the preview.
func TestTheServerSeesItsOwnName(t *testing.T) {
	r := start(t, hello)
	c := r.entered(t)
	req, _ := http.NewRequest(http.MethodPost, r.g.Origin()+"/api", strings.NewReader("x"))
	req.Header.Set("Origin", r.g.Origin())
	req.Header.Set("Referer", r.g.Origin()+"/cart?a=1")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.AddCookie(&http.Cookie{Name: "session", Value: "s1"})
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	own := "localhost:" + strconv.Itoa(r.port)
	got := r.last.Load()
	if got.Host != own || got.Header.Get("Origin") != "http://"+own || got.Header.Get("Referer") != "http://"+own+"/cart?a=1" || got.Header.Get("Cookie") != "session=s1" || got.Header.Get("X-Forwarded-Host") != "" {
		t.Errorf("the server saw Host %q and %v", got.Host, got.Header)
	}
}

// TestARedirectStaysOnTheServer: no redirect leads the web view to another
// port, to the device or to another site.
func TestARedirectStaysOnTheServer(t *testing.T) {
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Location", req.URL.Query().Get("to"))
		w.WriteHeader(http.StatusFound)
	})
	c := r.entered(t)
	own := strconv.Itoa(r.port)
	for _, tc := range []struct{ to, dest, want string }{
		{"/next?a=1", "document", "/next?a=1"},
		{"next", "document", "next"},
		{"http://localhost:" + own + "/in", "document", "/in"},
		{"http://127.0.0.1:" + own, "document", "/"},
		{"http://localhost:" + own + "//evil.example/", "document", ""},
		{"http://localhost:1/", "document", ""},
		{"http://127.0.0.1:22/", "empty", ""},
		{"http://user@localhost:" + own + "/", "document", ""},
		{"http://evil.example/", "document", ""},
		{"https://evil.example/", "document", ""},
		{"https://evil.example/", "", ""},
		{"https://cdn.example/a.png", "image", ""},
		{"HTTPS://evil.example/", "document", ""},
		{"https://evil.example/", "iframe", ""},
		{"https://127.0.0.1:8443/", "image", ""},
		{"https://192.168.1.1/", "image", ""},
		{"https://localhost/", "image", ""},
		{"https://app.localhost/", "image", ""},
		{"https://router/", "image", ""},
		{"https://2130706433/", "image", ""},
		{"https://0x7f000001/", "image", ""},
		{"//evil.example/", "document", ""},
		{"/\\evil.example/", "document", ""},
		{"javascript:alert(1)", "document", ""},
		{"tuios://pair?x", "document", ""},
		{"file:///etc/passwd", "document", ""},
	} {
		req, _ := http.NewRequest(http.MethodGet, r.g.Origin()+"/?"+url.Values{"to": {tc.to}}.Encode(), nil)
		if tc.dest != "" {
			req.Header.Set("Sec-Fetch-Dest", tc.dest)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if got := res.Header.Get("Location"); got != tc.want || (tc.want == "") != (res.StatusCode == http.StatusBadGateway) {
			t.Errorf("%s for %q: %s to %q, want %q", tc.to, tc.dest, res.Status, got, tc.want)
		}
	}
}

// TestAnAnswerKeepsThePageInside: the page's cookies stay with its host, the
// server cannot replace the cookie of the preview, and its own policy counts
// beside the policy of the preview.
func TestAnAnswerKeepsThePageInside(t *testing.T) {
	r := start(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; Domain=preview.localhost; Path=/")
		w.Header().Add("Set-Cookie", cookieName+"=stolen; Path=/")
		w.Header().Set("Content-Security-Policy", "img-src 'none'")
		w.Header().Set("Clear-Site-Data", "*")
		w.Header().Set("Refresh", "0; url=http://localhost:1/")
		w.Header().Set("Connection-Allowlist", "(response-origin \"https://*:*\"); webrtc=allow")
	})
	res, err := r.entered(t).Get(r.g.Origin() + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := res.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "a=1; Path=/" {
		t.Errorf("cookies %q", got)
	}
	if got := res.Header.Values("Content-Security-Policy"); len(got) != 2 || got[0] != "img-src 'none'" || !strings.HasPrefix(got[1], "default-src 'self' ws://"+r.g.host) {
		t.Errorf("policies %q", got)
	}
	if got := res.Header.Values("Connection-Allowlist"); len(got) != 1 || got[0] != "(response-origin); redirects=allow; webrtc=block" {
		t.Errorf("allowlists %q", got)
	}
	if res.Header.Get("Clear-Site-Data") != "" || res.Header.Get("Refresh") != "" {
		t.Errorf("headers %v", res.Header)
	}
}

// TestCloseEndsEveryConnection: a stream and a web socket of the page end
// with the preview, and the port is free again.
func TestCloseEndsEveryConnection(t *testing.T) {
	ended := make(chan string, 2)
	r := start(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Upgrade") == "" {
			_, _ = io.WriteString(w, "data: 1\n\n")
			w.(http.Flusher).Flush()
			<-req.Context().Done()
			ended <- "stream"
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_ = rw.Flush()
		_, _ = io.Copy(conn, rw)
		ended <- "socket"
	})
	c := r.entered(t)
	c.Timeout = 0
	res, err := c.Get(r.g.Origin() + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if line, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil || line != "data: 1\n" {
		t.Fatalf("the stream gave %q, %v", line, err)
	}
	ws, err := net.Dial("tcp", r.addr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.Close() }()
	_ = ws.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(ws, "GET /ws HTTP/1.1\r\nHost: "+r.g.host+"\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: "+base64.StdEncoding.EncodeToString(make([]byte, 16))+"\r\nOrigin: "+r.g.Origin()+"\r\nCookie: "+cookieName+"="+r.g.cookie+"\r\n\r\n")
	br := bufio.NewReader(ws)
	if up, err := http.ReadResponse(br, nil); err != nil || up.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("the web socket did not open: %v, %v", up, err)
	}
	_, _ = io.WriteString(ws, "ping")
	echo := make([]byte, 4)
	if _, err := io.ReadFull(br, echo); err != nil || string(echo) != "ping" {
		t.Fatalf("the web socket gave %q, %v", echo, err)
	}
	r.g.Close()
	for range 2 {
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("a connection to the server outlives the preview")
		}
	}
	if _, err := br.ReadByte(); err == nil {
		t.Error("the page's web socket outlives the preview")
	}
	ln, err := net.Listen("tcp", r.addr())
	if err != nil {
		t.Fatalf("the port of the preview is still taken: %v", err)
	}
	_ = ln.Close()
}

// TestTheHostNameIsStableAndSecret: the same key gives the page its storage
// back, and another server gets another name.
func TestTheHostNameIsStableAndSecret(t *testing.T) {
	name := func(k string) string {
		g, err := Start(Options{Port: 80, Key: key(k), Dial: func(context.Context) (net.Conn, error) { return nil, io.EOF }})
		if err != nil {
			t.Fatal(err)
		}
		defer g.Close()
		return g.host
	}
	if a, b := name("a"), name("b"); a == b || a != name("a") || !strings.Contains(a, "."+Domain+":") {
		t.Errorf("the names are %s and %s", a, b)
	}
}

// TestPathTakesOnlyPagesOfThePreview: an address of another place has no
// path, so the web view does not open it.
func TestPathTakesOnlyPagesOfThePreview(t *testing.T) {
	r := start(t, hello)
	for address, want := range map[string]string{
		r.g.Origin() + "/a?b=1#c": "/a?b=1#c",
		r.g.Open("/in?x=1"):       "/in?x=1",
		r.g.Origin() + "//evil/":  "/",
		"https://" + r.g.host:     "",
		"http://evil.example/":    "",
		"http://" + r.addr():      "",
		"http://u@" + r.g.host:    "",
		"about:blank":             "",
		"http://localhost:1/":     "",
	} {
		if got, ok := r.g.Path(address); got != want || ok != (want != "") {
			t.Errorf("Path(%s) = %q, %v, want %q", address, got, ok, want)
		}
	}
	own := "http://localhost:" + strconv.Itoa(r.port)
	if got, ok := r.g.ServerPath(own + "/cart"); !ok || got != "/cart" {
		t.Errorf("the server's own address gives %q, %v", got, ok)
	}
	if got, ok := r.g.ServerPath("http://localhost:1/cart"); ok {
		t.Errorf("another port gives %q", got)
	}
}

// TestAskTellsWebServersApart: a port that speaks no HTTP is not a web
// server, and one that says nothing ends the question.
func TestAskTellsWebServersApart(t *testing.T) {
	serve := func(answer string) func(context.Context) (net.Conn, error) {
		return func(context.Context) (net.Conn, error) {
			near, far := net.Pipe()
			go func() {
				_, _ = http.ReadRequest(bufio.NewReader(far))
				_, _ = io.WriteString(far, answer)
				_ = far.Close()
			}()
			return near, nil
		}
	}
	for _, tc := range []struct {
		answer, title string
		web           bool
	}{
		{"HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<title>\n Shop &amp; Co </title>", "Shop & Co", true},
		{"HTTP/1.1 404 Not Found\r\nContent-Type: text/plain\r\n\r\nno", "", true},
		{"SSH-2.0-OpenSSH\r\n", "", false},
		{"", "", false},
	} {
		if web, title, err := Ask(t.Context(), 80, serve(tc.answer)); web != tc.web || title != tc.title || err != nil {
			t.Errorf("%q: %v, %q, %v", tc.answer, web, title, err)
		}
	}
	if _, _, err := Ask(t.Context(), 80, func(context.Context) (net.Conn, error) { return nil, io.EOF }); err != io.EOF {
		t.Errorf("a refused dial gives %v", err)
	}
}

func TestAllowAnyWebViewDesktopStillEnforcesHostAndCookie(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "desktop-preview-ok")
	}))
	defer srv.Close()
	_, pStr, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(pStr)
	g, err := Start(Options{
		Port:            port,
		Key:             []byte("desktop-key-0123456789abcdef"),
		AllowAnyWebView: true,
		Dial: func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	cl := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				_, p, _ := net.SplitHostPort(addr)
				return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:"+p)
			},
		},
	}

	req, _ := http.NewRequest(http.MethodGet, g.Open("/"), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15")
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("entry with Safari UA = %d, want 303", res.StatusCode)
	}
	cookies := res.Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected preview cookie from entry")
	}

	badHost, _ := http.NewRequest(http.MethodGet, g.Origin()+"/", nil)
	badHost.Host = "127.0.0.1"
	badHost.AddCookie(cookies[0])
	resBadHost, err := cl.Do(badHost)
	if err != nil {
		t.Fatal(err)
	}
	resBadHost.Body.Close()
	if resBadHost.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong Host = %d, want 403", resBadHost.StatusCode)
	}

	noCookie, _ := http.NewRequest(http.MethodGet, g.Origin()+"/", nil)
	resNoCookie, err := cl.Do(noCookie)
	if err != nil {
		t.Fatal(err)
	}
	resNoCookie.Body.Close()
	if resNoCookie.StatusCode != http.StatusForbidden {
		t.Fatalf("missing cookie = %d, want 403", resNoCookie.StatusCode)
	}

	good, _ := http.NewRequest(http.MethodGet, g.Origin()+"/", nil)
	good.AddCookie(cookies[0])
	resGood, err := cl.Do(good)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resGood.Body)
	resGood.Body.Close()
	if resGood.StatusCode != http.StatusOK || string(body) != "desktop-preview-ok" {
		t.Fatalf("valid desktop request = %d %q, want 200 desktop-preview-ok", resGood.StatusCode, string(body))
	}
}
