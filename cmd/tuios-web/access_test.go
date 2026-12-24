package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/sip"
)

type idleModel struct{}

func (idleModel) Init() tea.Cmd                       { return nil }
func (idleModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return idleModel{}, nil }
func (idleModel) View() tea.View                      { return tea.NewView("") }

func reserveWebPort(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve the WebTransport port: %v", err)
	}
	start := pc.LocalAddr().(*net.UDPAddr).Port - 1
	_ = pc.Close()
	port, err := freePortPair(start, 200, listenLoopback)
	if err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(port)
}

func listenLoopback(network string, port int) (io.Closer, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if network == "udp" {
		return net.ListenPacket("udp", addr)
	}
	return net.Listen("tcp", addr)
}

func freePortPair(start, tries int, listen func(network string, port int) (io.Closer, error)) (int, error) {
	var last error
	for p := start; p > 1024 && p > start-tries; p-- {
		tcp, err := listen("tcp", p)
		if err != nil {
			last = err
			continue
		}
		udp, err := listen("udp", p+1)
		_ = tcp.Close()
		if err != nil {
			last = err
			continue
		}
		_ = udp.Close()
		return p, nil
	}
	return 0, fmt.Errorf("no free TCP port below a free UDP port from %d: %v", start, last)
}

// TestFreePortPairSkipsAPortThatRefusesAccess holds the port helper to skip a
// port that does not bind, whatever the error. On Windows a port in an
// excluded range fails with an access error (WSAEACCES), and the next port is
// often free.
func TestFreePortPairSkipsAPortThatRefusesAccess(t *testing.T) {
	refused := errors.New("bind: An attempt was made to access a socket in a way forbidden by its access permissions")
	var tried []string
	listen := func(network string, port int) (io.Closer, error) {
		tried = append(tried, fmt.Sprintf("%s:%d", network, port))
		switch {
		case network == "tcp" && port == 49765:
			return nil, refused
		case network == "udp" && port == 49765:
			return nil, refused
		}
		return io.NopCloser(nil), nil
	}
	got, err := freePortPair(49765, 10, listen)
	if err != nil {
		t.Fatalf("freePortPair: %v (tried %v)", err, tried)
	}
	if got != 49763 {
		t.Fatalf("freePortPair = %d, want 49763: TCP 49765 and UDP 49765 refuse access (tried %v)", got, tried)
	}
	if _, err := freePortPair(49765, 1, listen); err == nil || !strings.Contains(err.Error(), "access permissions") {
		t.Fatalf("with one try the refused port must fail with its error, got %v", err)
	}
}

func startAccessServer(t *testing.T, access *webAccess) string {
	t.Helper()
	port := reserveWebPort(t)

	cfg := sip.DefaultConfig()
	cfg.Host = "127.0.0.1"
	cfg.Port = port
	access.apply(&cfg)
	hold, err := access.holdWebTransport(cfg)
	if err != nil {
		t.Fatalf("hold the WebTransport port: %v", err)
	}
	if hold != nil {
		t.Cleanup(func() { _ = hold.Close() })
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = sip.NewServer(cfg).ServeWithProgram(ctx, func(sess sip.Session) *tea.Program {
			return tea.NewProgram(idleModel{}, sip.MakeOptions(sess)...)
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})

	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+port, time.Second)
		if err == nil {
			_ = c.Close()
			return port
		}
		if time.Now().After(deadline) {
			t.Fatalf("web server never listened: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func upgrade(t *testing.T, port, host, origin, auth string) int {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	var req bytes.Buffer
	fmt.Fprintf(&req, "GET /ws HTTP/1.1\r\nHost: %s\r\n", host)
	if origin != "" {
		fmt.Fprintf(&req, "Origin: %s\r\n", origin)
	}
	if auth != "" {
		fmt.Fprintf(&req, "Authorization: Basic %s\r\n", base64.StdEncoding.EncodeToString([]byte(auth)))
	}
	req.WriteString("Upgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	if _, err := conn.Write(req.Bytes()); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read handshake answer: %v", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// TestLoopbackRefusesAForeignHost is the DNS rebinding case. A web page on
// evil.example whose name now resolves to 127.0.0.1 opens a WebSocket to the
// server. Origin and Host both say evil.example, so the same-origin rule
// passes. The Host check must stop it.
func TestLoopbackRefusesAForeignHost(t *testing.T) {
	access, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "localhost", port: "7681", noAuth: true})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	port := startAccessServer(t, access)

	evil := "evil.example:" + port
	if code := upgrade(t, port, evil, "http://"+evil, ""); code == http.StatusSwitchingProtocols {
		t.Fatalf("a rebinding page on %s got a session", evil)
	}

	for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
		h := host + ":" + port
		if code := upgrade(t, port, h, "http://"+h, ""); code != http.StatusSwitchingProtocols {
			t.Errorf("a page on %s was refused with %d", h, code)
		}
	}
}

// TestAllowHostAddsAName: a reverse proxy on this machine forwards its own
// name in Host. --allow-host lets that name through, and the password still
// applies.
func TestAllowHostAddsAName(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte("proxy-pw\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	access, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "127.0.0.1", port: "7681", passwordFile: file, allowHosts: []string{"term.example"}})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	port := startAccessServer(t, access)
	h := "term.example:" + port
	if code := upgrade(t, port, h, "http://"+h, "tuios:proxy-pw"); code != http.StatusSwitchingProtocols {
		t.Fatalf("an allowed host was refused with %d", code)
	}
	if code := upgrade(t, port, h, "http://"+h, ""); code != http.StatusUnauthorized {
		t.Fatalf("an allowed host with no password got %d, want 401", code)
	}
	other := "other.example:" + port
	if code := upgrade(t, port, other, "http://"+other, "tuios:proxy-pw"); code == http.StatusSwitchingProtocols {
		t.Fatal("a host that is not on the list got a session")
	}
}

// TestAllowHostRules: --allow-host needs a password or --no-auth, works only
// on a loopback bind, and takes a host name with no port.
func TestAllowHostRules(t *testing.T) {
	t.Setenv(webPasswordEnv, "")
	for name, tc := range map[string]struct {
		f    webAccessFlags
		fail bool
	}{
		"no password":        {webAccessFlags{host: "localhost", allowHosts: []string{"term.example"}}, true},
		"no-auth":            {webAccessFlags{host: "localhost", allowHosts: []string{"term.example"}, noAuth: true}, false},
		"random password":    {webAccessFlags{host: "localhost", allowHosts: []string{"term.example"}, randomPassword: true}, false},
		"with a port":        {webAccessFlags{host: "localhost", allowHosts: []string{"term.example:443"}, randomPassword: true}, true},
		"a URL":              {webAccessFlags{host: "localhost", allowHosts: []string{"https://term.example"}, randomPassword: true}, true},
		"on a network bind":  {webAccessFlags{host: "0.0.0.0", allowHosts: []string{"term.example"}, randomPassword: true}, true},
		"an IPv6 literal ok": {webAccessFlags{host: "localhost", allowHosts: []string{"[fd00::1]"}, randomPassword: true}, false},
		"a wildcard":         {webAccessFlags{host: "localhost", allowHosts: []string{"*"}, randomPassword: true}, true},
	} {
		_, err := planWebAccess(&bytes.Buffer{}, tc.f)
		if tc.fail && err == nil {
			t.Errorf("%s: accepted", name)
		}
		if !tc.fail && err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

// TestLoopbackNeedsAPasswordOrNoAuth: every user on this machine can open a
// loopback port, so a loopback bind with no password is refused unless
// --no-auth says so, as the SSH server refuses it without keys. The menu
// offers a password and --no-auth, and no SSH tunnel to a machine it is on.
//
// Negative control: with the loopback case in planWebAccess back to a note
// and a plan, the first plan is accepted.
func TestLoopbackNeedsAPasswordOrNoAuth(t *testing.T) {
	t.Setenv(webPasswordEnv, "")
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		var out bytes.Buffer
		_, err := planWebAccess(&out, webAccessFlags{host: host, port: "7681"})
		if !errors.Is(err, errNoWebAuth) {
			t.Errorf("--host %s with no password: got %v, want the no password refusal", host, err)
			continue
		}
		menu := out.String()
		for _, want := range []string{"--random-password", "--password-file", "--no-auth", "Every user on this machine"} {
			if !strings.Contains(menu, want) {
				t.Errorf("--host %s: the menu does not name %q:\n%s", host, want, menu)
			}
		}
		if strings.Contains(menu, "is not this machine") || strings.Contains(menu, "ssh -L") {
			t.Errorf("--host %s: the menu reads as for a network bind:\n%s", host, menu)
		}
	}

	var out bytes.Buffer
	if _, err := planWebAccess(&out, webAccessFlags{host: "localhost", port: "7681", noAuth: true}); err != nil {
		t.Fatalf("--host localhost --no-auth: refused: %v", err)
	}
	if !strings.Contains(out.String(), "Anyone on this machine") {
		t.Errorf("--host localhost --no-auth: the warning is %q, want who can connect", out.String())
	}
}

// TestPasswordGuardsTheSession drives the handshake with and without the
// password.
func TestPasswordGuardsTheSession(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte("s3cret-horse\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	access, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "127.0.0.1", port: "7681", passwordFile: file})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	port := startAccessServer(t, access)
	h := "127.0.0.1:" + port

	if code := upgrade(t, port, h, "http://"+h, ""); code != http.StatusUnauthorized {
		t.Errorf("no password: got %d, want 401", code)
	}
	if code := upgrade(t, port, h, "http://"+h, "tuios:wrong"); code != http.StatusUnauthorized {
		t.Errorf("wrong password: got %d, want 401", code)
	}
	if code := upgrade(t, port, h, "http://"+h, "tuios:s3cret-horse"); code != http.StatusSwitchingProtocols {
		t.Errorf("right password: got %d, want 101", code)
	}
}

// TestNetworkBindNeedsAPassword: a bind outside this machine gives a shell to
// anyone who reaches the port. TLS encrypts the traffic but does not say who
// is connecting, so --auto-tls alone is not enough.
func TestNetworkBindNeedsAPassword(t *testing.T) {
	t.Setenv(webPasswordEnv, "")
	var out bytes.Buffer
	_, err := planWebAccess(&out, webAccessFlags{host: "0.0.0.0", port: "7681"})
	if err == nil {
		t.Fatal("a network bind with no password was accepted")
	}
	if !strings.Contains(out.String(), "--random-password") || !strings.Contains(out.String(), "--password-file") {
		t.Fatalf("the refusal does not say how to set a password:\n%s", out.String())
	}

	for name, f := range map[string]webAccessFlags{
		"random password": {host: "0.0.0.0", port: "7681", randomPassword: true},
		"no-auth":         {host: "192.168.1.20", port: "7681", noAuth: true, tls: true},
	} {
		if _, err := planWebAccess(&bytes.Buffer{}, f); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}

	if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "", port: "7681"}); err == nil {
		t.Error("an empty host, which listens on every interface, was served with no password")
	}
}

// TestNoAuthRefusedOnWildcardBind: 0.0.0.0 and :: also listen on loopback,
// and sip checks the Host header only for a loopback bind address. With
// --no-auth there is no password either, so a page in a browser on this
// machine that points its own name at 127.0.0.1 gets a shell.
func TestNoAuthRefusedOnWildcardBind(t *testing.T) {
	t.Setenv(webPasswordEnv, "")
	for _, host := range []string{"0.0.0.0", "::", "[::]", "::0", "0:0:0:0:0:0:0:0", "::ffff:0.0.0.0", "::%lo", "[::%lo]", "::%1"} {
		var out bytes.Buffer
		_, err := planWebAccess(&out, webAccessFlags{host: host, port: "7681", noAuth: true, tlsArgs: " --insecure"})
		if !errors.Is(err, errNoAuthWildcard) {
			t.Errorf("--host %s --no-auth: got %v, want the wildcard refusal", host, err)
			continue
		}
		for _, want := range []string{"localhost", "--random-password", "--password-file"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("--host %s --no-auth: the refusal does not name %s: %v", host, want, err)
			}
		}
	}

	for name, f := range map[string]webAccessFlags{
		"loopback no-auth":     {host: "127.0.0.1", port: "7681", noAuth: true},
		"LAN address no-auth":  {host: "192.168.1.20", port: "7681", noAuth: true, tls: true},
		"wildcard random pass": {host: "0.0.0.0", port: "7681", randomPassword: true},
	} {
		if _, err := planWebAccess(&bytes.Buffer{}, f); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}

	var out bytes.Buffer
	if _, err := planWebAccess(&out, webAccessFlags{host: "0.0.0.0", port: "7681"}); err == nil {
		t.Fatal("a wildcard bind with no password was accepted")
	}
	if strings.Contains(out.String(), "--no-auth") {
		t.Errorf("the menu for 0.0.0.0 offers --no-auth:\n%s", out.String())
	}
}

// TestNoAuthOnANetworkAddressNeedsTLS: sip checks the Host header only for a
// loopback or wildcard bind. On a LAN address with --no-auth, a web page that
// points its own name at that address passed the check and opened a shell.
// Over TLS the browser refuses the certificate for that name, so the page
// cannot connect.
func TestNoAuthOnANetworkAddressNeedsTLS(t *testing.T) {
	t.Setenv(webPasswordEnv, "")
	for _, host := range []string{"192.168.1.20", "10.0.0.5", "fe80::1", "box.lan"} {
		_, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: host, port: "7681", noAuth: true, tlsArgs: " --insecure"})
		if !errors.Is(err, errNoAuthPlainNetwork) {
			t.Errorf("ASSERTION: --host %s --no-auth with no TLS: got %v, want a refusal", host, err)
			continue
		}
		for _, want := range []string{"--auto-tls", "--random-password"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("--host %s --no-auth: the refusal does not name %s: %v", host, want, err)
			}
		}
		if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: host, port: "7681", noAuth: true, tls: true}); err != nil {
			t.Errorf("--host %s --no-auth with TLS: refused: %v", host, err)
		}
	}
	if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "127.0.0.1", port: "7681", noAuth: true}); err != nil {
		t.Errorf("--host 127.0.0.1 --no-auth: refused: %v", err)
	}
}

// TestRandomPasswordIsPrinted: the generated password is long and printed once,
// with a URL that carries it.
func TestRandomPasswordIsPrinted(t *testing.T) {
	a, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", port: "7681", randomPassword: true})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	var out bytes.Buffer
	a.announcePassword(&out)
	if len(a.password) < 20 {
		t.Fatalf("password %q is too short", a.password)
	}
	if !strings.Contains(out.String(), a.password) {
		t.Fatalf("the password is not printed:\n%s", out.String())
	}
	b, _ := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", port: "7681", randomPassword: true})
	if a.password == b.password {
		t.Fatal("two runs made the same password")
	}
}

// TestPasswordFromEnvLeavesTheEnvironment: panes inherit this process's
// environment. The password must not reach them.
func TestPasswordFromEnvLeavesTheEnvironment(t *testing.T) {
	t.Setenv(webPasswordEnv, "from-the-env")
	a, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", port: "7681"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if a.password != "from-the-env" {
		t.Fatalf("password = %q", a.password)
	}
	if _, set := os.LookupEnv(webPasswordEnv); set {
		t.Fatalf("%s is still set, so every pane can read it", webPasswordEnv)
	}
}

// TestPasswordFileChecks: a file others can read, an empty file, and two
// password sources at once are all refused.
func TestPasswordFileChecks(t *testing.T) {
	t.Setenv(webPasswordEnv, "")
	dir := t.TempDir()

	empty := filepath.Join(dir, "empty")
	_ = os.WriteFile(empty, []byte("\n"), 0o600)
	if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", passwordFile: empty}); err == nil {
		t.Error("an empty password file was accepted")
	}

	if runtime.GOOS != "windows" {
		open := filepath.Join(dir, "open")
		_ = os.WriteFile(open, []byte("pw"), 0o600)
		_ = os.Chmod(open, 0o644)
		if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", passwordFile: open}); err == nil {
			t.Error("a password file others can read was accepted")
		}
	}

	good := filepath.Join(dir, "good")
	_ = os.WriteFile(good, []byte("pw"), 0o600)
	if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", passwordFile: good, randomPassword: true}); err == nil {
		t.Error("two password sources were accepted")
	}
	if _, err := planWebAccess(&bytes.Buffer{}, webAccessFlags{host: "0.0.0.0", passwordFile: good, noAuth: true}); err == nil {
		t.Error("a password with --no-auth was accepted")
	}
}
