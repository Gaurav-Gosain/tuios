package session

// More tests from the access-break review: scope over restarts and
// upgrades, the list, and noise.

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// TestBreakAnAgentThatEndsDuringAnUpgradeGetsItsAccessBack: a live upgrade
// keeps "for this task" access (loadAccess with adopted). The new daemon reads
// the access file after it adopts the panes. Until then the access store is
// empty, so noteAccessEvent drops the event of an agent that ends
// (access.go noteAccessEvent returns when held is 0). loadAccess then gives
// the access back to a pane whose agent has ended, because it checks only
// that the pane is there.
func TestBreakAnAgentThatEndsDuringAnUpgradeGetsItsAccessBack(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))

	// The new daemon of the upgrade, before it reads the access file.
	f.d.access.mu.Lock()
	f.d.access.records = nil
	f.d.access.held.Store(0)
	f.d.setExtraLocked(pane)
	f.d.access.mu.Unlock()

	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateNone, Source: AgentSourceScreen}); err != nil {
		t.Fatal(err)
	}
	f.until("the agent has ended", func() bool { return agentStateOf(t, f.sess, pane) == AgentStateNone })
	time.Sleep(200 * time.Millisecond * testDeadlineScale)

	f.d.loadAccess(true)
	if g, _ := f.d.manager.grants.effective(pane); g.Has(GrantWrite) {
		t.Errorf("the agent ended before the new daemon read the access file, and the pane holds write again: %s", g)
	}
}

// TestBreakAnAllowedPaneThatIsGoneStaysHidden: after a cold restart,
// loadAccess keeps every "Always for this pane" record, also for a pane that
// is not there (access.go loadAccess). The grant goes into the grant table at
// once (setExtraLocked), and the list leaves the record out because it finds
// no pane (accessEntries). The person cannot see or remove it.
func TestBreakAnAllowedPaneThatIsGoneStaysHidden(t *testing.T) {
	f := newAccessFixture(t)
	const gone = "0f0f0f0f-0000-4000-8000-000000000001"
	saved := []*accessRecord{{
		ID: "r1", State: AccessAllowed, Kind: AccessPane, Access: config.PaneGrantWrite,
		Scope: AccessAlways, Window: gone, At: time.Now().UnixNano(),
	}}
	data, err := jsonx.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirOf(accessPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(accessPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.access.mu.Lock()
	f.d.access.records = nil
	f.d.access.mu.Unlock()
	f.d.loadAccess(false)

	listed := false
	for _, e := range f.entries() {
		listed = listed || e.Window == gone
	}
	held := f.d.manager.grants.extraOf(gone).grants
	if !listed && held.Has(GrantWrite) {
		t.Errorf("a pane that is not there holds write in the grant table (%s), and the list does not show it, so the person cannot remove it", held)
	}
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}

// TestBreakOneMachineFillsTheLimitForEveryone: the limits are 3 open
// requests for each pane or machine, and 64 in all (openAccessLocked). A
// machine with no pinned key gives its own name on each link connection
// (link_policy.go verbLinkPeer). With one name for each connection it fills
// all 64, and then no pane of this machine can ask.
func TestBreakOneMachineFillsTheLimitForEveryone(t *testing.T) {
	f := newAccessFixture(t)
	nonce := attachTUI(t, LinkHumanSocketPath(f.sp), "crew").HumanNonce()
	opened := 0
	for i := range accessMaxOpen + 8 {
		cs := &connState{viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "box" + strconv.Itoa(i)}
		if _, verr := f.d.requestMachineAccess(cs, config.LinkAllowRespond, nonce); verr == nil {
			opened++
		}
	}
	pane := f.pane("web", GrantRead)
	if resp := f.ask(pane, "write"); resp["error"] != nil {
		t.Errorf("one machine opened %d requests under %d names of its own, and a pane of this machine can no longer ask: %v", opened, opened, resp["error"])
	}
}
