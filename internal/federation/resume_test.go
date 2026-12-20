package federation

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeResumer struct {
	sock string
	done chan struct{}
	once sync.Once

	down       atomic.Int64
	reconnects atomic.Int32

	mu    sync.Mutex
	conns []net.Conn
}

func (f *fakeResumer) OpenStream(ctx context.Context, _ StreamOpen) (io.ReadWriteCloser, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", f.sock)
	if err == nil {
		f.mu.Lock()
		f.conns = append(f.conns, c)
		f.mu.Unlock()
	}
	return c, err
}

func (f *fakeResumer) Done() <-chan struct{} { return f.done }
func (f *fakeResumer) Err() error            { return nil }
func (f *fakeResumer) Close() error {
	f.once.Do(func() { close(f.done) })
	f.mu.Lock()
	for _, c := range f.conns {
		_ = c.Close()
	}
	f.mu.Unlock()
	return nil
}
func (f *fakeResumer) Reconnect()          { f.reconnects.Add(1) }
func (f *fakeResumer) Down() time.Duration { return time.Duration(f.down.Load()) }

func resumerRig(t *testing.T) (*Manager, *fakeResumer, *atomic.Bool, *atomic.Int32) {
	t.Helper()
	var hang atomic.Bool
	stub := startStubDaemon(t, func(verb string, _ json.RawMessage) (any, *RemoteError) {
		if hang.Load() {
			time.Sleep(2 * time.Second)
		}
		return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
	})
	f := &fakeResumer{sock: stub.path, done: make(chan struct{})}
	var dials atomic.Int32
	opts := testOptions(nil)
	opts.Heartbeat = 50 * time.Millisecond
	opts.HeartbeatTimeout = 100 * time.Millisecond
	opts.DialStreams = func(ctx context.Context, h Host) (StreamLink, error) {
		dials.Add(1)
		return f, nil
	}
	m := managerFor(t, opts, Host{Name: "mac", Addr: "mac", Transport: TransportTRP})
	waitForStatus(t, m, "mac", StatusUp)
	return m, f, &hang, &dials
}

func report(t *testing.T, m *Manager) HostReport {
	t.Helper()
	r, ok := m.Report("mac")
	if !ok {
		t.Fatal("no report for the host")
	}
	return r
}

// TestAResumingLinkIsKeptWhenPingsFail checks that a TRP link that resumes
// its session is not torn down when its pings fail: it is asked to connect
// again, its status says so only after a long gap, and no drop is counted.
// A drop ends every stream of the link, which is what killed runs on a
// laptop that slept.
//
// How it could pass wrongly: the pings might never fail, so the test waits
// for a Reconnect, which only a failed ping asks for.
func TestAResumingLinkIsKeptWhenPingsFail(t *testing.T) {
	m, f, hang, dials := resumerRig(t)
	hang.Store(true)
	deadline := time.Now().Add(15 * time.Second)
	for f.reconnects.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the failed pings never asked the link to connect again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r := report(t, m); r.Status != StatusUp || r.Drops != 0 {
		t.Fatalf("ASSERTION: after a failed ping the link is %s with %d drops, want up with none", r.Status, r.Drops)
	}
	f.down.Store(int64(quietDown + time.Second))
	waitForStatus(t, m, "mac", StatusReconnecting)
	hang.Store(false)
	f.down.Store(0)
	waitForStatus(t, m, "mac", StatusUp)
	if r := report(t, m); r.Drops != 0 || dials.Load() != 1 {
		t.Fatalf("ASSERTION: the link counted %d drops and dialed %d times, want 0 and 1", r.Drops, dials.Load())
	}
}

// TestAResumingLinkIsDialedAgainAfterTheGrace checks the other side: a link
// with no connection for longer than resumeGrace is dialed again from the
// start, so a host that is gone does not read as reconnecting forever.
func TestAResumingLinkIsDialedAgainAfterTheGrace(t *testing.T) {
	m, f, hang, dials := resumerRig(t)
	f.down.Store(int64(resumeGrace + time.Second))
	hang.Store(true)
	deadline := time.Now().Add(15 * time.Second)
	for dials.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: a link down past the grace was not dialed again (status %s)", report(t, m).Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
