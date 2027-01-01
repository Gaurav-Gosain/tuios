package session

import (
	"context"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const silentHostLimit = 3 * time.Second

func startHubWithSilentHost(t *testing.T) (hub *Daemon, far *farSide, slow *atomic.Int64) {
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

	slow = new(atomic.Int64)
	dial := far.dialer(func() (net.Conn, error) {
		conn, err := net.DialTimeout("unix", far.socket, 3*time.Second)
		return slowConn{conn, slow}, err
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
	return hub, far, slow
}

type slowConn struct {
	net.Conn
	delay *atomic.Int64
}

func (c slowConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if d := time.Duration(c.delay.Load()); d > 0 {
		<-time.After(d)
	}
	return n, err
}

func waitForBuild(t *testing.T, hub *Daemon) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), fleetBudget*testDeadlineScale)
	defer cancel()
	if got := hub.federation.SettledReport(ctx, "build"); got.Status != federation.StatusUp {
		t.Fatalf("build did not come up: %+v", got)
	}
}

func listedHost(t *testing.T, res map[string]any, host string) map[string]any {
	t.Helper()
	hosts, _ := res["hosts"].([]any)
	for _, h := range hosts {
		if m, _ := h.(map[string]any); m["host"] == host {
			return m
		}
	}
	t.Fatalf("host %q is not in the list: %v", host, res)
	return nil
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

// TestAHostListingKeepsASilentHost covers wait_ms: the listing comes back at
// the limit, holds the rows of the host that answered, and names the one that
// did not.
func TestAHostListingKeepsASilentHost(t *testing.T) {
	hub, _, _ := startHubWithSilentHost(t)
	waitForBuild(t, hub)
	c := hubVerb(t)
	for _, verb := range []string{"list-host-sessions", "list-host-agents"} {
		t.Run(verb, func(t *testing.T) {
			start := time.Now()
			res := result(t, c.call(t, `{"id":1,"verb":"`+verb+`","params":{"wait_ms":1000}}`))
			if took := time.Since(start); took > silentHostLimit*testDeadlineScale {
				t.Errorf("a listing with a limit of 1 s took %s", took)
			}
			gone := listedHost(t, res, "gone")
			if gone["no_answer"] != true || gone["error"] == "" {
				t.Errorf("the silent host is not marked: %v", gone)
			}
			build := listedHost(t, res, "build")
			if build["no_answer"] != nil || build["error"] != nil {
				t.Errorf("the host that answered is marked as silent: %v", build)
			}
			if rows, _ := build["sessions"].([]any); verb == "list-host-sessions" && len(rows) != 1 {
				t.Errorf("build has one session, the listing has %v", build)
			}
		})
	}
}

// TestAShortWaitDoesNotCutTheLink covers a host that answers more slowly than
// the caller waits. Giving up on the answer must leave the link in place, or a
// slow machine would be dialed again after every listing.
func TestAShortWaitDoesNotCutTheLink(t *testing.T) {
	hub, far, slow := startHubWithSilentHost(t)
	waitForBuild(t, hub)
	waitFleetLive(t, hub, "build")
	c := hubVerb(t)
	dials := far.dialCount()
	slow.Store(int64(300 * time.Millisecond))
	for range 6 {
		res := result(t, c.call(t, `{"id":1,"verb":"list-host-agents","params":{"host":"build","all":true,"wait_ms":100}}`))
		if listedHost(t, res, "build")["no_answer"] != true {
			t.Errorf("build answers after 300 ms, and a wait of 100 ms does not say so: %v", res)
		}
	}
	slow.Store(0)
	res := result(t, c.call(t, `{"id":1,"verb":"list-host-sessions","params":{"host":"build"}}`))
	if rows, _ := listedHost(t, res, "build")["sessions"].([]any); len(rows) != 1 {
		t.Errorf("build does not answer after the short waits: %v", res)
	}
	if got := far.dialCount(); got != dials {
		t.Errorf("the hub dialed build %d more times", got-dials)
	}
}

// TestTheHostListDoesNotWaitForASilentHost covers list-hosts just after a
// start: with wait_ms it says which host is up, and that the other one is
// still connecting.
func TestTheHostListDoesNotWaitForASilentHost(t *testing.T) {
	hub, _, _ := startHubWithSilentHost(t)
	waitForBuild(t, hub)
	c := hubVerb(t)
	start := time.Now()
	res := result(t, c.call(t, `{"id":1,"verb":"list-hosts","params":{"wait_ms":300}}`))
	if took := time.Since(start); took > silentHostLimit*testDeadlineScale {
		t.Errorf("a list with a limit of 0.3 s took %s", took)
	}
	if got := listedHost(t, res, "gone")["status"]; got != string(federation.StatusConnecting) {
		t.Errorf("the silent host has the status %v", got)
	}
	if got := listedHost(t, res, "build")["status"]; got != string(federation.StatusUp) {
		t.Errorf("the host that answered has the status %v", got)
	}
}

// TestCardsOfAllHostsDoNotWaitForASilentHost covers the board: a host whose
// link was never up is named in hosts_down, and the cards of the others come
// back without waiting for its dial to give up.
func TestCardsOfAllHostsDoNotWaitForASilentHost(t *testing.T) {
	hub, far, _ := startHubWithSilentHost(t)
	waitForBuild(t, hub)
	sess := far.daemon.manager.AllSessions()[0]
	if err := sess.mutateState(func(st *SessionState) error {
		st.Tasks = append(st.Tasks, TaskState{ID: "t1", Title: "far card", Stage: TaskStageTodo, Project: "example.test/repo"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c := hubVerb(t)
	start := time.Now()
	res := result(t, c.call(t, `{"id":1,"verb":"list-tasks","params":{"all_sessions":true,"hosts":true}}`))
	if took := time.Since(start); took > (hostAskBudget+silentHostLimit)*testDeadlineScale {
		t.Errorf("the cards took %s", took)
	}
	rows, _ := res["tasks"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["host"] != "build" {
		t.Errorf("the card of build is not in the list: %v", rows)
	}
	down, _ := res["hosts_down"].([]any)
	if len(down) != 1 || down[0].(map[string]any)["host"] != "gone" {
		t.Errorf("the silent host is not named: %v", down)
	}
}
