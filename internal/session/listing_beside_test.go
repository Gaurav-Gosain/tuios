package session

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

type stillLine struct {
	net.Conn
	hold *sync.RWMutex
}

func (l stillLine) Write(p []byte) (int, error) {
	l.hold.RLock()
	defer l.hold.RUnlock()
	return l.Conn.Write(p)
}

type listed struct {
	n   int
	out *DirListingPayload
	err error
}

type listingRig struct {
	hub       *Daemon
	c         *TUIClient
	line      sync.RWMutex
	far, near string
	pty       string
	folders   []string
}

func newListingRig(t *testing.T) *listingRig {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	r := &listingRig{}
	dir, err := os.MkdirTemp("", "far")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for i := range 3 * listingsTogether {
		folder := filepath.Join(dir, "tree", fmt.Sprint(i))
		if err := os.MkdirAll(filepath.Join(folder, fmt.Sprint("in", i)), 0o700); err != nil {
			t.Fatal(err)
		}
		r.folders = append(r.folders, folder)
	}
	far := &farSide{socket: filepath.Join(dir, "s")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(far.daemon.Stop)
	r.hub = NewDaemon(&DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "build", Addr: "unused"}},
		HostDial: far.dialer(func() (net.Conn, error) {
			c, err := net.DialTimeout("unix", far.socket, 3*time.Second)
			return stillLine{c, &r.line}, err
		}),
	})
	if err := r.hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.hub.Stop)
	waitForHostUp(t, r.hub, "build")
	sess := makeSessionWithWindow(t, r.hub, "work")
	if _, err := sess.AddDaemonWindow("away", nil); err != nil {
		t.Fatal(err)
	}
	_ = sess.mutateState(func(st *SessionState) error {
		r.near, r.pty, r.far = st.Windows[0].ID, st.Windows[0].PTYID, st.Windows[1].ID
		st.Windows[1].Host = "build"
		return nil
	})
	socket, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	r.c = attachTUI(t, socket, "work")
	r.c.StartReadLoop()
	return r
}

func (r *listingRig) ask(n int) <-chan listed {
	answers := make(chan listed, n)
	for i := range n {
		go func() {
			out, err := r.c.ReadDir(r.far, r.folders[i], 10, true)
			answers <- listed{i, out, err}
		}()
	}
	return answers
}

func (r *listingRig) check(t *testing.T, answers <-chan listed, n int) {
	t.Helper()
	for range n {
		a := <-answers
		if a.err != nil || a.out.Err != "" || a.out.Dir != r.folders[a.n] || !slices.Equal(a.out.Entries, []DirEntry{{Name: fmt.Sprint("in", a.n), IsDir: true}}) {
			t.Errorf("folder %d: got %+v, %v", a.n, a.out, a.err)
		}
	}
}

func (r *listingRig) running() int32 {
	r.hub.clientsMu.RLock()
	defer r.hub.clientsMu.RUnlock()
	var n int32
	for _, cs := range r.hub.clients {
		n += cs.listings.Load()
	}
	return n
}

func (r *listingRig) busy() int {
	r.hub.requests.mu.Lock()
	defer r.hub.requests.mu.Unlock()
	return r.hub.requests.active
}

// TestAListingOfAHostHoldsNoOtherMessage: while the line to a host stands
// still, a client that waits for folders of that host still gets its other
// answers.
//
// The ways this can fail, written down first:
//   - the listing holds the messages of its client, the keys among them
//   - an answer goes to the wrong folder
//   - a live upgrade does not see that a listing runs
//   - the count of running listings does not go back to zero
func TestAListingOfAHostHoldsNoOtherMessage(t *testing.T) {
	r := newListingRig(t)
	r.line.Lock()
	answers := r.ask(5)
	waitUntil(t, func() bool { return r.running() == 5 }, "five listings run")
	began := time.Now()
	if _, err := r.c.GetTerminalState(r.pty, 0, 0); err != nil {
		t.Errorf("the pane was not read: %v", err)
	}
	t.Logf("a pane is read in %v beside five listings that wait", time.Since(began))
	if n := len(answers); n != 0 {
		t.Errorf("setup: %d listings came over a line that stands still", n)
	}
	if n := r.busy(); n < 5 {
		t.Errorf("a live upgrade sees %d requests, want 5 or more", n)
	}
	r.line.Unlock()
	r.check(t, answers, 5)
	waitUntil(t, func() bool { return r.running() == 0 && r.busy() == 0 }, "nothing runs any more")
}

// TestOneClientRunsAFewListingsTogether: a client that asks for more folders
// than the limit gets every answer, and the daemon works on a few at a time.
func TestOneClientRunsAFewListingsTogether(t *testing.T) {
	r := newListingRig(t)
	n := len(r.folders)
	r.line.Lock()
	answers := r.ask(n)
	waitUntil(t, func() bool { return r.running() > listingsTogether }, "the limit is reached")
	if got := r.running(); got != listingsTogether+1 {
		t.Errorf("%d listings run, want %d", got, listingsTogether+1)
	}
	r.line.Unlock()
	r.check(t, answers, n)
	waitUntil(t, func() bool { return r.running() == 0 && r.busy() == 0 }, "nothing runs any more")
}
