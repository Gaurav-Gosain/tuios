package session

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

type fleetMeterConn struct {
	net.Conn
	rx, tx *atomic.Int64
}

func (c *fleetMeterConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.rx != nil {
		c.rx.Add(int64(n))
	}
	return n, err
}

func (c *fleetMeterConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 && c.tx != nil {
		c.tx.Add(int64(n))
	}
	return n, err
}

// TestHostFleetLiveCacheAvoidsRedundantNetworkCalls verifies that once a peer's
// hostFleet event stream is live and cached, repeated list-host-sessions and
// list-host-agents calls (and TUI reactions to MsgHostsChanged) read from the
// live cache with zero network bytes over the federation link, while still
// reflecting remote updates after fleet.refresh.
func TestHostFleetLiveCacheAvoidsRedundantNetworkCalls(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))

	dir, err := os.MkdirTemp("", "fleetcache")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	far := &farSide{socket: filepath.Join(dir, "s")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far-mac", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(far.daemon.Stop)

	farSess := makeSessionWithWindow(t, far.daemon, "remote-work")
	farWin := farSess.GetState().Windows[0].ID
	rawSet, _ := jsonx.Marshal(map[string]any{
		"session": "remote-work", "window": farWin, "state": "working", "harness": "claude-code", "message": "testing",
	})
	if _, verr := far.daemon.verbSetAgentState(nil, rawSet); verr != nil {
		t.Fatalf("verbSetAgentState: %v", verr)
	}

	var linkRx, linkTx atomic.Int64
	hub := NewDaemon(&DaemonConfig{
		Version:            "hub",
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "mac", Addr: "unused"}},
		HostDial: far.dialer(func() (net.Conn, error) {
			c, err := net.DialTimeout("unix", far.socket, 3*time.Second)
			if err != nil {
				return nil, err
			}
			return &fleetMeterConn{Conn: c, rx: &linkRx, tx: &linkTx}, nil
		}),
	})
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Stop)

	waitForHostUp(t, hub, "mac")
	waitFleetLive(t, hub, "mac")

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s, ok1 := hub.fleet.liveSessions("mac")
		a, ok2 := hub.fleet.liveAgents("mac")
		if ok1 && len(s) == 1 && ok2 && len(a) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	hubC := hubVerb(t)

	// 10 calls to list-host-sessions and 10 calls to list-host-agents must send 0 bytes across the federation link.
	rx0, tx0 := linkRx.Load(), linkTx.Load()
	for i := range 10 {
		res := result(t, hubC.call(t, fmt.Sprintf(`{"id":%d,"verb":"list-host-sessions","params":{}}`, 10+i)))
		hosts, _ := res["hosts"].([]any)
		found := false
		for _, h := range hosts {
			if m := h.(map[string]any); m["host"] == "mac" && m["events"] == fleetEventsLive {
				if sessions, _ := m["sessions"].([]any); len(sessions) == 1 {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("list-host-sessions call %d missing cached mac session: %v", i, res)
		}
	}
	for i := range 10 {
		res := result(t, hubC.call(t, fmt.Sprintf(`{"id":%d,"verb":"list-host-agents","params":{}}`, 30+i)))
		hosts, _ := res["hosts"].([]any)
		found := false
		for _, h := range hosts {
			if m := h.(map[string]any); m["host"] == "mac" && m["events"] == fleetEventsLive {
				if agents, _ := m["agents"].([]any); len(agents) == 1 {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("list-host-agents call %d missing cached mac agent: %v", i, res)
		}
	}
	if gotRx, gotTx := linkRx.Load()-rx0, linkTx.Load()-tx0; gotRx != 0 || gotTx != 0 {
		t.Fatalf("20 cached host listings sent network traffic: rx=%d B tx=%d B, want 0", gotRx, gotTx)
	}

	// Verify localAgentRows direct conversion matches expected fields (no double-JSON).
	localSess := makeSessionWithWindow(t, hub, "local-work")
	localWin := localSess.GetState().Windows[0].ID
	rawLocal, _ := jsonx.Marshal(map[string]any{
		"session": "local-work", "window": localWin, "state": "needs_input", "harness": "codex", "message": "approve",
	})
	if _, verr := hub.verbSetAgentState(nil, rawLocal); verr != nil {
		t.Fatalf("local verbSetAgentState: %v", verr)
	}
	res := result(t, hubC.call(t, `{"id":99,"verb":"list-host-agents","params":{"host":"local"}}`))
	hosts, _ := res["hosts"].([]any)
	if len(hosts) != 1 {
		t.Fatalf("local list-host-agents hosts = %v, want 1", hosts)
	}
	agents, _ := hosts[0].(map[string]any)["agents"].([]any)
	if len(agents) != 1 {
		t.Fatalf("local agents = %v, want 1", agents)
	}
	row := agents[0].(map[string]any)
	if row["window_id"] != localWin || row["state"] != "needs_input" || row["harness_id"] != "codex" || row["message"] != "approve" {
		t.Fatalf("local agent row mismatch: %v", row)
	}
}

func TestHostFleetCacheSkipsInFlightAndDirtyRefresh(t *testing.T) {
	f := &hostFleet{
		hosts: map[string]*fleetHost{
			"mac": {
				name:        "mac",
				events:      fleetEventsLive,
				sessionsOut: []remoteSessionRow{{Name: "s0"}},
				sessionsAt:  time.Now(),
				agents:      []remoteAgentRow{{Session: "s0", WindowID: "w1"}},
				agentsAt:    time.Now(),
			},
		},
	}
	if _, ok := f.liveSessions("mac"); !ok {
		t.Fatal("expected clean liveSessions hit")
	}
	if _, ok := f.liveAgents("mac"); !ok {
		t.Fatal("expected clean liveAgents hit")
	}

	// While a refresh is in flight over the network, do not serve stale cache.
	f.hosts["mac"].refreshing = 1
	if _, ok := f.liveSessions("mac"); ok {
		t.Fatal("liveSessions must miss while refresh is in flight")
	}
	if _, ok := f.liveAgents("mac"); ok {
		t.Fatal("liveAgents must miss while refresh is in flight")
	}
	f.hosts["mac"].refreshing = 0

	// After a failed refresh leaves dirty set, do not serve stale cache.
	f.hosts["mac"].sessionsDirty = true
	f.hosts["mac"].agentsDirty = true
	if _, ok := f.liveSessions("mac"); ok {
		t.Fatal("liveSessions must miss when sessionsDirty is set")
	}
	if _, ok := f.liveAgents("mac"); ok {
		t.Fatal("liveAgents must miss when agentsDirty is set")
	}

	// A slow direct fetch from an older generation must not overwrite rows or clear dirty.
	oldSessGen, oldAgGen := f.gens("mac")
	f.hosts["mac"].sessionsGen++
	f.hosts["mac"].agentsGen++
	f.storeSessionsIfGen("mac", []remoteSessionListRow{{Name: "stale"}}, oldSessGen)
	f.storeAgentsIfGen("mac", []remoteAgentRow{{Session: "stale"}}, oldAgGen)
	if !f.hosts["mac"].sessionsDirty || f.hosts["mac"].sessionsOut[0].Name != "s0" {
		t.Fatalf("stale storeSessionsIfGen clobbered cache: dirty=%v rows=%+v", f.hosts["mac"].sessionsDirty, f.hosts["mac"].sessionsOut)
	}
	if !f.hosts["mac"].agentsDirty || f.hosts["mac"].agents[0].Session != "s0" {
		t.Fatalf("stale storeAgentsIfGen clobbered cache: dirty=%v rows=%+v", f.hosts["mac"].agentsDirty, f.hosts["mac"].agents)
	}

	// Cache entries older than fleetLiveCacheTTL must miss so non-event fields refresh.
	f.hosts["mac"].sessionsDirty = false
	f.hosts["mac"].agentsDirty = false
	f.hosts["mac"].sessionsAt = time.Now().Add(-fleetLiveCacheTTL - time.Millisecond)
	f.hosts["mac"].agentsAt = time.Now().Add(-fleetLiveCacheTTL - time.Millisecond)
	if _, ok := f.liveSessions("mac"); ok {
		t.Fatal("expired liveSessions must miss")
	}
	if _, ok := f.liveAgents("mac"); ok {
		t.Fatal("expired liveAgents must miss")
	}
}
