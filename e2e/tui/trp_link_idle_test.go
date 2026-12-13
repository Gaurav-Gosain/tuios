package tuie2e

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestTRPHostLinkStaysUpWhenIdleOverTCP keeps an idle host link up over the
// TCP carrier for longer than the server's auth limit, three times over.
//
// How it could pass wrongly, and what holds each case:
//   - The link could run over QUIC: the server listens on TCP only, and its
//     log must name a session over tcp.
//   - The link could drop and come back between two reads: the drop count
//     must stay 0 the whole time.
func TestTRPHostLinkStaysUpWhenIdleOverTCP(t *testing.T) {
	near, env, mark, srv := trpHostRigServer(t, func(s trpServer) string { return s.pin }, "trp_no_quic=1")
	waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
		h, out := farHost(t, near, env)
		return h.Status == "up", out
	})
	if b, _ := os.ReadFile(srv.log); !strings.Contains(string(b), "over tcp") {
		t.Fatalf("the link did not run over TCP:\n%s", b)
	}
	start := time.Now()
	const idle = 3*time.Minute + 15*time.Second
	waitUntil(t, "the idle link was not checked for long enough", idle+time.Minute, func() (bool, string) {
		h, out := farHost(t, near, env)
		if h.Drops != 0 || h.Status != "up" {
			t.Fatalf("ASSERTION: the idle TCP link dropped after %v: %+v\n%s", time.Since(start).Round(time.Second), h, out)
		}
		return time.Since(start) > idle, out
	})
	noSSH(t, mark)
}
