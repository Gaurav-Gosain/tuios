package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/sip"
	"github.com/coder/websocket"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const (
	wsOutput = '1'
	wsResize = '2'
	wsClose  = '7'
)

type webExitRun struct {
	daemon *session.Daemon
	name   string
	conn   *websocket.Conn

	mu     sync.Mutex
	seen   strings.Builder
	closed bool
	done   chan struct{}
}

func startWebExitRun(t *testing.T, name string) *webExitRun {
	t.Helper()
	d := startWebDaemon(t)
	return dialWebRun(t, d, serveWeb(t, name), name, nil)
}

func startWebDaemon(t *testing.T) *session.Daemon {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	if runtime.GOOS == "windows" {
		t.Setenv("SHELL", "cmd.exe")
	} else {
		t.Setenv("SHELL", "/bin/sh")
	}

	d := session.NewDaemon(&session.DaemonConfig{Version: "test", DisableAutoRestore: true})
	if err := d.Start(); err != nil {
		t.Fatalf("daemon start: %v", err)
	}
	t.Cleanup(d.Stop)
	return d
}

func serveWeb(t *testing.T, name string) string {
	t.Helper()
	webServerConfig.defaultSession = name
	webServerConfig.ephemeral = false
	webServerConfig.version = "test"

	return serveWebOn(t, func() string { return reserveWebPort(t) })
}

func serveWebOn(t *testing.T, nextPort func() string) string {
	t.Helper()
	for tries := 1; ; tries++ {
		port := nextPort()
		cfg := sip.DefaultConfig()
		cfg.Host = "127.0.0.1"
		cfg.Port = port
		cfg.AllowInsecureNoTLS = true
		installInboxLink(&cfg)

		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan struct{})
		var serveErr error
		go func() {
			defer close(ended)
			serveErr = sip.NewServer(cfg).ServeWithProgram(ctx, createTUIOSProgram)
		}()
		t.Cleanup(func() {
			cancel()
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				t.Log("web server did not shut down within timeout")
			}
		})
		if webServerListens(t, port, ended) {
			return port
		}
		var listen *net.OpError
		if !errors.As(serveErr, &listen) || tries == 5 {
			t.Fatalf("the web server did not start: %v", serveErr)
		}
		t.Logf("another program took port %s: %v", port, serveErr)
	}
}

func webServerListens(t *testing.T, port string, ended <-chan struct{}) bool {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; {
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", port))
		if err == nil {
			_ = conn.Close()
		}
		select {
		case <-ended:
			return false
		case <-time.After(20 * time.Millisecond):
		}
		if err == nil {
			return true
		}
		if time.Now().After(deadline) {
			t.Fatalf("the web server does not listen: %v", err)
		}
	}
}

// TestTheWebServerOfATestMovesFromATakenPort: a port of this machine cannot be
// kept free, and an outgoing connection took the one that a test had looked up.
// The server ended with an error that no test read, and each dial was refused.
func TestTheWebServerOfATestMovesFromATakenPort(t *testing.T) {
	startWebDaemon(t)
	webServerConfig.defaultSession, webServerConfig.ephemeral, webServerConfig.version = "taken", false, "test"
	far, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = far.Close() }()
	taken := reserveWebPort(t)
	own, err := net.ResolveTCPAddr("tcp", net.JoinHostPort("127.0.0.1", taken))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := (&net.Dialer{LocalAddr: own}).Dial("tcp", far.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	ports := []string{taken, reserveWebPort(t)}
	next := func() string {
		p := ports[0]
		if len(ports) > 1 {
			ports = ports[1:]
		}
		return p
	}
	if port := serveWebOn(t, next); port == taken {
		t.Fatalf("the server says it listens on port %s, which another connection holds", port)
	}
}

func dialWebRun(t *testing.T, d *session.Daemon, port, name string, header http.Header) *webExitRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	url := "ws://127.0.0.1:" + port + "/ws"
	var conn *websocket.Conn
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, _, derr := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: header})
		if derr == nil {
			conn = c
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("could not connect to the web server: %v", derr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })

	size, _ := json.Marshal(map[string]int{"cols": 120, "rows": 40})
	if err := conn.Write(ctx, websocket.MessageBinary, append([]byte{wsResize}, size...)); err != nil {
		t.Fatalf("send initial size: %v", err)
	}

	run := &webExitRun{daemon: d, name: name, conn: conn, done: make(chan struct{})}
	go func() {
		defer close(run.done)
		for {
			_, data, rerr := conn.Read(ctx)
			if rerr != nil {
				return
			}
			if len(data) == 0 {
				continue
			}
			switch data[0] {
			case wsOutput:
				run.mu.Lock()
				run.seen.Write(data[1:])
				run.mu.Unlock()
			case wsClose:
				run.mu.Lock()
				run.closed = true
				run.mu.Unlock()
				return
			}
		}
	}()

	painted := time.Now().Add(15 * time.Second)
	for {
		if len(run.text()) > 0 {
			break
		}
		if time.Now().After(painted) {
			t.Fatalf("the browser client never painted a frame")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return run
}

func (r *webExitRun) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seen.String()
}

func (r *webExitRun) waitForClose(t *testing.T, d time.Duration) string {
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(d):
		t.Fatalf("the browser client was never told the session ended: it is still showing a session that is gone\n--- last output ---\n%s",
			printable(r.text()))
	}
	return printable(r.text())
}

func printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || (r >= ' ' && r < 0x7f) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 2000 {
		out = out[len(out)-2000:]
	}
	return out
}

// TestWebClientEndsWithAMessageWhenItsSessionIsKilled drives the real web stack:
// a browser's websocket, sip, the TUI, and a daemon session killed underneath it.
func TestWebClientEndsWithAMessageWhenItsSessionIsKilled(t *testing.T) {
	run := startWebExitRun(t, "webe2ekilled")

	killer := session.NewTUIClient()
	if err := killer.Connect("test", 80, 24); err != nil {
		t.Fatalf("killer connect: %v", err)
	}
	defer func() { _ = killer.Close() }()
	if err := killer.KillSessionByName(run.name); err != nil {
		t.Fatalf("kill session: %v", err)
	}

	out := run.waitForClose(t, 20*time.Second)
	for _, want := range []string{"stopped", "Connect again"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the browser client ended without saying %q:\n%s", want, out)
		}
	}
}

// TestWebClientEndsWithAMessageWhenTheDaemonDies is the same run with the daemon
// taken away instead of the session.
func TestWebClientEndsWithAMessageWhenTheDaemonDies(t *testing.T) {
	run := startWebExitRun(t, "webe2elost")

	run.daemon.Stop()

	out := run.waitForClose(t, 20*time.Second)
	for _, want := range []string{"daemon", "Connect again"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the browser client ended without saying %q:\n%s", want, out)
		}
	}
}
