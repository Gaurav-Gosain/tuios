package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestAMachineThatLinksInIsDialedBack: a machine that was off opens its own
// link to this one when it is on again. This one dials it then, whatever the
// case of the name it gives, and does not wait for the end of its backoff.
func TestAMachineThatLinksInIsDialedBack(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	dials := make(chan string, 32)
	d := NewDaemon(&DaemonConfig{
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "laptop", Addr: "unused"}, {Name: "build", Addr: "unused"}},
		HostDial: func(_ context.Context, h federation.Host) (federation.Transport, error) {
			dials <- h.Name
			return nil, errors.New("the host is off")
		},
	})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Stop)
	seen := map[string]int{}
	pollUntil(t, 30*time.Second, "the backoff of both hosts grows", func() bool {
		for {
			select {
			case h := <-dials:
				seen[h]++
			default:
				return seen["laptop"] >= 3 && seen["build"] >= 3
			}
		}
	})
	result(t, linkPeer(t, dialLink(t, d.manager.SocketPath()), "Laptop"))
	select {
	case h := <-dials:
		if h != "laptop" {
			t.Fatalf("the daemon dialed %s first", h)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the daemon did not dial the machine that linked in")
	}
}
