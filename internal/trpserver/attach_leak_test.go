package trpserver_test

import (
	"bytes"
	"fmt"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

func paneWorkers() []string {
	var buf bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&buf, 1)
	var left []string
	for g := range strings.SplitSeq(buf.String(), "\n\n") {
		for _, f := range []string{"(*attachment).servePane", "(*paneView).serve", "(*clientSession).serveInput", "(*bridge).readPane", "(*bridge).watchInput", "trplink.Run"} {
			if strings.Contains(g, f) {
				left = append(left, g)
				break
			}
		}
	}
	return left
}

func attachPanes(t *testing.T, c *trpclient.Client, round, panes int) {
	t.Helper()
	at, err := c.AttachLink(federation.StreamOpen{From: "hub"})
	if err != nil {
		t.Fatalf("attach %d: %v", round, err)
	}
	defer func() { _ = at.Close() }()
	_ = at.SetDeadline(time.Now().Add(20 * time.Second))
	go func() {
		for i := range panes {
			id := fmt.Sprintf("%036d", i)
			if session.WritePTYInput(at, id, []byte("k")) != nil || session.WritePTYOutput(at, id, []byte("x")) != nil {
				return
			}
		}
	}()
	seen, typed := map[string]bool{}, map[string]bool{}
	for len(seen) < panes || len(typed) < panes {
		m, err := session.ReadMessage(at)
		if err != nil {
			t.Fatalf("attach %d got the output of %d and the input of %d of %d panes: %v", round, len(seen), len(typed), panes, err)
		}
		id, _, err := session.ParseBinaryPTYMessage(m.Payload)
		if err != nil {
			continue
		}
		switch m.Type {
		case session.MsgPTYOutput:
			seen[id] = true
		case session.MsgInput:
			typed[id] = true
		}
	}
}

// TestADetachEndsThePaneStreams attaches to many panes and detaches, several
// times over one client that stays connected, as a host link does. Each
// attach must get all its panes, and a detach must leave no stream behind.
func TestADetachEndsThePaneStreams(t *testing.T) {
	for _, tc := range []struct {
		name           string
		tcp, stateSync bool
	}{{"quic", false, false}, {"quic state sync", false, true}, {"tcp", true, false}, {"tcp state sync", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newResumeRig(t, time.Minute)
			r.relay.blockUDP.Store(tc.tcp)
			c := r.dial(t, trpclient.Options{HostAttach: true, StateSync: tc.stateSync})
			for round := range 4 {
				attachPanes(t, c, round+1, 70)
			}
			var left []string
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				if left = paneWorkers(); len(left) == 0 {
					return
				}
			}
			t.Fatalf("goroutines of closed attaches still run:\n%s", strings.Join(left, "\n\n"))
		})
	}
}
