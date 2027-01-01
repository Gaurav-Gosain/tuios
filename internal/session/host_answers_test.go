package session

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const silentHostLimit = 3 * time.Second

func startHubWithSilentHost(t *testing.T) (hub *Daemon, far *farSide) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))

	far = &farSide{socket: filepath.Join(testutil.RuntimeDir(t), "far")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far-build", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatalf("start the far daemon: %v", err)
	}
	t.Cleanup(far.daemon.Stop)
	makeSessionWithWindow(t, far.daemon, "remote-work")

	dial := far.dialer(func() (net.Conn, error) {
		return net.DialTimeout("unix", far.socket, 3*time.Second)
	})
	hub = NewDaemon(&DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "build", Addr: "unused"}, {Name: "gone", Addr: "unused"}},
		HostDial: func(ctx context.Context, h federation.Host) (federation.Transport, error) {
			if h.Name == "gone" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return dial(ctx, h)
		},
	})
	if err := hub.Start(); err != nil {
		t.Fatalf("start the hub daemon: %v", err)
	}
	t.Cleanup(hub.Stop)
	return hub, far
}

// TestAConnectionToAHostDoesNotWaitForAnotherHost covers a fleet with one
// machine that is asleep. Opening a connection to a machine that answers must
// not wait until the first dial of the other one gives up.
func TestAConnectionToAHostDoesNotWaitForAnotherHost(t *testing.T) {
	startHubWithSilentHost(t)
	c := hubVerb(t)
	start := time.Now()
	res := result(t, c.call(t, `{"id":1,"verb":"open-host-connection","params":{"host":"build"}}`))
	if took := time.Since(start); took > silentHostLimit*testDeadlineScale {
		t.Errorf("the connection to build took %s", took)
	}
	if res["host"] != "build" || res["daemon_version"] != "far-build" {
		t.Errorf("the reply does not describe build: %v", res)
	}
}
