package session

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestAClientThatAsksForALostHostMakesItsLinkDial: a client that shows a
// session of another machine asks for it again while the link is down. The link
// then dials within 5 seconds and not at the end of a longer backoff.
func TestAClientThatAsksForALostHostMakesItsLinkDial(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	far := &farSide{socket: filepath.Join(testutil.RuntimeDir(t), "far")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far-build", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(far.daemon.Stop)
	var off atomic.Bool
	dials := make(chan struct{}, 32)
	dial := far.dialer(func() (net.Conn, error) { return net.DialTimeout("unix", far.socket, 3*time.Second) })
	hub := NewDaemon(&DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "build", Addr: "unused"}},
		HostDial: func(ctx context.Context, h federation.Host) (federation.Transport, error) {
			if off.Load() {
				dials <- struct{}{}
				return nil, errors.New("connect: no route to host")
			}
			return dial(ctx, h)
		},
	})
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Stop)
	waitForBuild(t, hub)
	off.Store(true)
	far.mu.Lock()
	for _, l := range far.links {
		_ = l.Close()
	}
	far.mu.Unlock()
	for range 3 {
		select {
		case <-dials:
		case <-time.After(20 * time.Second):
			t.Fatal("the link stopped dialing")
		}
	}
	at := time.Now()
	c := NewTUIClient()
	defer c.Close()
	if _, err := c.ConnectThroughHost("build", "test", 80, 24, nil); err == nil {
		t.Fatal("the client reached a host that is off")
	}
	select {
	case <-dials:
	case <-time.After(7 * time.Second):
		t.Fatalf("no dial in %v after the client asked", time.Since(at))
	}
}
