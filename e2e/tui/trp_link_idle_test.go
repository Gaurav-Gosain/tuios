package tuie2e

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestTRPHostLinkStaysUpWhenIdleOverTCP keeps an idle host link up over the
// TCP carrier for longer than the server's auth limit, which is 60 seconds.
// The nightly run sets TUIOS_E2E_LONG_WAITS and holds it for three limits.
//
// How it could pass wrongly, and what holds each case:
//   - The link could run over QUIC: the server listens on TCP only, and its
//     log must name a session over tcp.
//   - The link could drop and come back between two reads: the drop count
//     must stay 0 the whole time.
//   - The link could end and resume its session at once, which is no drop:
//     the server's log must name no ended connection and no resumed session.
func TestTRPHostLinkStaysUpWhenIdleOverTCP(t *testing.T) {
	near, env, mark, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "trp_no_quic=1")
	waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
		h, out := farHost(t, near, env)
		return h.Status == "up", out
	})
	log := func() string {
		b, err := os.ReadFile(srv.log)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.Contains(log(), "over tcp") {
		t.Fatalf("the link did not run over TCP:\n%s", log())
	}
	start := time.Now()
	idle := 75 * time.Second
	if os.Getenv("TUIOS_E2E_LONG_WAITS") == "1" {
		idle = 3*time.Minute + 15*time.Second
	}
	waitUntil(t, "the idle link was not checked for long enough", idle+time.Minute, func() (bool, string) {
		h, out := farHost(t, near, env)
		if h.Drops != 0 || h.Status != "up" {
			t.Fatalf("ASSERTION: the idle TCP link dropped after %v: %+v\n%s", time.Since(start).Round(time.Second), h, out)
		}
		if l := log(); strings.Contains(l, "over tcp ended: ") || strings.Contains(l, "resumed session") {
			t.Fatalf("ASSERTION: the server ended the idle TCP connection after %v:\n%s", time.Since(start).Round(time.Second), l)
		}
		return time.Since(start) > idle, out
	})
	noSSH(t, mark)
}
