package trpserver_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func answerLines(c net.Conn, br *bufio.Reader) {
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID int `json:"id"`
		}
		_ = jsonx.Unmarshal(line, &req)
		if _, err := fmt.Fprintf(c, "{\"id\":%d,\"result\":{\"protocol\":%d}}\n", req.ID, daemonclient.VerbProtocolVersion); err != nil {
			return
		}
	}
}

// TestAPairedDeviceConnectsOnce: a paired key may open host link streams only,
// and the device learns that from the server. It makes its link on the
// connection that it has, and the link resumes after a cut. A plain key gets a
// transport of the person, which is no link.
func TestAPairedDeviceConnectsOnce(t *testing.T) {
	up := func(t *testing.T, options string) (*resumeRig, daemonclient.Transport) {
		r := newKeyRig(t, 0, options)
		r.d.mu.Lock()
		r.d.serveMain = func(c net.Conn) { answerLines(c, bufio.NewReader(c)) }
		r.d.serveLink = answerLines
		r.d.mu.Unlock()
		r.relay.blockUDP.Store(true)
		tr, _, err := dial.DialTRP(t.Context(), dial.TRPConfig{Addrs: []string{r.relay.addr()}, Pin: r.srv.Pin(), Key: r.signer, Device: "phone", ClientVersion: "test", Log: t.Logf})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tr.Close() })
		if n := r.relay.made.Load(); n != 1 {
			t.Errorf("the device made %d connections, want 1", n)
		}
		return r, tr
	}
	t.Run("plain", func(t *testing.T) {
		if _, tr := up(t, ""); tr != nil {
			if _, ok := tr.(*dial.DirectTRP); !ok {
				t.Errorf("the transport is a %T", tr)
			}
		}
	})
	t.Run("paired", func(t *testing.T) {
		r, tr := up(t, `command="tuios stdio-proxy --as phone",restrict`)
		if _, ok := tr.(*dial.TRPLink); !ok {
			t.Fatalf("the transport is a %T", tr)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		conn, err := tr.Open(ctx, daemonclient.OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		vc, err := daemonclient.NewConn(conn, "test")
		if err != nil {
			t.Fatal(err)
		}
		defer vc.Close()
		r.relay.cut()
		if _, err := vc.Call("list-sessions", nil); err != nil {
			t.Errorf("a call after the cut: %v", err)
		}
		if r.slog.count("resumed session") == 0 {
			t.Errorf("the link did not resume its session:\n%s", r.slog)
		}
	})
}
