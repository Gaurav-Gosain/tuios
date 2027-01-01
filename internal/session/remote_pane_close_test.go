package session

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

type stillLink struct {
	federation.Transport
	hold *sync.Mutex
	gone chan struct{}
	once *sync.Once
}

func (l stillLink) Close() error {
	l.once.Do(func() { close(l.gone) })
	return l.Transport.Close()
}

func (l stillLink) Write(p []byte) (int, error) {
	for !l.hold.TryLock() {
		select {
		case <-l.gone:
			return 0, net.ErrClosed
		case <-time.After(time.Millisecond):
		}
	}
	defer l.hold.Unlock()
	return l.Transport.Write(p)
}

// TestClosingAPaneOnAStillLinkHoldsNothing: the line to a host takes no more
// bytes, and a pane of that host is closed.
//
// The ways this can fail, written down first:
//   - every pane and client waits until the link gives up
//   - ending a session with such panes waits as long
//   - the host is never told, and its pane goes on without an owner
func TestClosingAPaneOnAStillLinkHoldsNothing(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	dir, err := os.MkdirTemp("", "far")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	far := &farSide{socket: filepath.Join(dir, "s")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(far.daemon.Stop)
	var hold sync.Mutex
	hub := NewDaemon(&DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "build", Addr: "unused"}},
		HostDial: func(ctx context.Context, h federation.Host) (federation.Transport, error) {
			tr, err := far.dialer(func() (net.Conn, error) { return net.DialTimeout("unix", far.socket, 3*time.Second) })(ctx, h)
			if err != nil {
				return nil, err
			}
			return stillLink{tr, &hold, make(chan struct{}), new(sync.Once)}, nil
		},
	})
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Stop)
	waitForHostUp(t, hub, "build")
	work, other := makeSessionWithWindow(t, hub, "work"), makeSessionWithWindow(t, hub, "other")
	away := func(s *Session) WindowState {
		w, err := s.AddDaemonWindowWith(NewWindowOptions{Title: "away", Host: "build"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	hosted := func() int {
		far.daemon.hostedPanesMu.Lock()
		defer far.daemon.hostedPanesMu.Unlock()
		return len(far.daemon.hostedPanes)
	}
	first := away(work)
	away(other)
	waitUntil(t, func() bool { return hosted() == 2 }, "the host runs both panes")

	hold.Lock()
	release := sync.OnceFunc(hold.Unlock)
	defer release()
	began := time.Now()
	if err := work.ClosePTY(first.PTYID); err != nil {
		t.Error(err)
	}
	if work.GetPTY(work.GetState().Windows[0].PTYID) == nil {
		t.Error("the local pane is gone")
	}
	if err := hub.manager.DeleteSession("other"); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("closing two panes over a line that stands still took %v", took)
	}
	if n := hosted(); n != 2 {
		t.Errorf("setup: the host runs %d panes, so the line did not stand still", n)
	}
	release()
	waitUntil(t, func() bool { return hosted() == 0 }, "the host is told and ends both panes")
}
