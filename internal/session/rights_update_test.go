package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func fromAnOldTuios(t *testing.T, st *SessionState) *SessionState {
	t.Helper()
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var old SessionState
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	old.SaysGrantsBy = false
	for i := range old.Windows {
		w := &old.Windows[i]
		w.GrantsBy, w.OpenedBy, w.Under = "", "", nil
	}
	return &old
}

func restartedFromOld(t *testing.T, d *Daemon, session string) {
	t.Helper()
	saved := fromAnOldTuios(t, d.manager.GetSession(session).ResurrectionState())
	if err := d.manager.DeleteSession(session); err != nil {
		t.Fatal(err)
	}
	d.settle()
	d.closedFile.wait()
	forgetStandings(d)
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	path, err := getResurrectionPath(session)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := d.loadSavedSession(session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.restoreSession(st); err != nil {
		t.Fatal(err)
	}
}

func adoptedFromOld(t *testing.T, d *Daemon, session string) {
	t.Helper()
	was := d.manager.GetSession(session)
	rec := was.handoffRecord()
	rec.State = fromAnOldTuios(t, rec.State)
	if err := d.manager.DeleteSession(session); err != nil {
		t.Fatal(err)
	}
	for i := range rec.State.Windows {
		id := rec.State.Windows[i].ID
		eventually(t, "the closed pane gives up its grants", 5*time.Second, func() bool { _, ok := d.manager.grants.lookup(id); return !ok })
	}
	d.settle()
	forgetStandings(d)
	if _, _, err := d.adoptSession(rec, nil, nil); err != nil {
		t.Fatal(err)
	}
	for i := range rec.State.Windows {
		if w := &rec.State.Windows[i]; w.Host == "" {
			d.manager.grants.add(w.ID, w.PTYID, session, bornRights{held: savedGrants(w.Grants)})
		}
	}
	d.settle()
}

// TestAnUpdateTakesNothingFromPanesThatRun: a tuios that did not write down who
// set the grants saved the state or handed it over. An agent on the default
// keeps it, and so does a pane that the person gave more than its opener. An
// agent that starts after the update is limited.
func TestAnUpdateTakesNothingFromPanesThatRun(t *testing.T) {
	for how, update := range map[string]func(*testing.T, *Daemon, string){"a restart": restartedFromOld, "a live update": adoptedFromOld} {
		t.Run(how, func(t *testing.T) {
			d, worker, _, _, _ := rightsFixture(t)
			agentCaller(t, d, "a", worker)
			start := func() string {
				d.setApprovalPeer(as(worker, "person"))
				out, verr := callHandler(d, "start-agent", map[string]any{"session": "a", "agent": "sleep 600", "no_wait": true})
				if verr != nil {
					t.Fatal(verr)
				}
				return out.(map[string]any)["window_id"].(string)
			}
			plain, given := start(), start()
			setGrantsAsPerson(t, d, worker, "read", "write")
			sess := d.manager.GetSession("a")
			sess.saveGrants(plain, nil, "", false)
			d.manager.grants.set(plain, nil)
			more := GrantRead | GrantWrite | GrantRespond
			sess.saveGrants(given, &more, "", false)
			d.manager.grants.set(given, &more)

			update(t, d, "a")
			wantHeld(t, d, "the agent on the default", plain, GrantAdmin)
			wantHeld(t, d, "the agent that the person gave more", given, more)
			restored(t, d, "a", func() {})
			wantHeld(t, d, "the agent on the default, a restart later", plain, GrantAdmin)
			wantHeld(t, d, "the agent that the person gave more, a restart later", given, more)

			agentCaller(t, d, "a", worker)
			after := start()
			if held, _ := d.manager.grants.effective(after); !(GrantRead | GrantWrite).Covers(held) {
				t.Errorf("an agent that started after the update holds %s", held)
			}
		})
	}
}

// TestAConfigThatDoesNotLoadTakesNothing: the daemon starts, and config.toml
// has an error. A pane that came over a pinned link keeps its grants, the
// limits are those of the last run, and the Inbox says what happened. When the
// person applies the repaired file, its limits count.
func TestAConfigThatDoesNotLoadTakesNothing(t *testing.T) {
	d, _, _, _, _ := rightsFixture(t)
	list, open, write := config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowWrite
	hosts := func(words ...string) map[string]config.HostConfig {
		return map[string]config.HostConfig{"hub": {Allow: words, Pair: "one"}}
	}
	d.SetLinkPolicies(hosts(list, open, write))
	id := startsOver(t, d, &connState{clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true, linkPinned: true, linkPair: "one"}, "far")
	wantHeld(t, d, "at its birth", id, agentChildGrants)

	broken := func() {
		d.configUnread.Store(true)
		d.SetLinkPolicies(nil)
	}
	restored(t, d, "far", broken)
	wantHeld(t, d, "the file does not load", id, agentChildGrants)
	d.noteConfigUnread()
	said := func() bool {
		for _, it := range openItems(t, d.attention) {
			if it.Name == configUnreadNotice {
				return true
			}
		}
		return false
	}
	if !said() {
		t.Error("the Inbox does not say that the file does not load")
	}

	cfg := config.DefaultConfig()
	cfg.Hosts = hosts(list, open, write)
	d.applyUserConfig(cfg, false)
	wantHeld(t, d, "the file loads again and waits for the person", id, agentChildGrants)
	d.applyUserConfig(cfg, true)
	wantHeld(t, d, "the person applied the file", id, agentChildGrants)
	if said() {
		t.Error("the Inbox still says that the file does not load")
	}
	cfg.Hosts = hosts(list, open)
	d.applyUserConfig(cfg, true)
	wantHeld(t, d, "the person took write from the link", id, GrantRead|GrantFan)
}

// TestApplyAfterAConfigThatDidNotLoadKeepsALinkedPane: other panes open and
// close while the person applies the repaired file.
func TestApplyAfterAConfigThatDidNotLoadKeepsALinkedPane(t *testing.T) {
	d, _, _, _, _ := rightsFixture(t)
	cfg := config.DefaultConfig()
	cfg.Hosts = map[string]config.HostConfig{"hub": {Allow: []string{config.LinkAllowList, config.LinkAllowOpen, config.LinkAllowWrite}, Pair: "one"}}
	d.SetLinkPolicies(cfg.Hosts)
	id := startsOver(t, d, &connState{clientID: "far", viaLink: true, linkPeer: "hub", linkPane: "lead", linkPaneAgent: true, linkPinned: true, linkPair: "one"}, "far")
	for range 200 {
		d.configUnread.Store(true)
		d.SetLinkPolicies(nil)
		var stop atomic.Bool
		var wg sync.WaitGroup
		wg.Go(func() {
			for !stop.Load() {
				d.settle()
			}
		})
		d.applyUserConfig(cfg, true)
		stop.Store(true)
		wg.Wait()
		wantHeld(t, d, "the person applied the file on a busy daemon", id, agentChildGrants)
		if t.Failed() {
			return
		}
	}
}

// TestAnUnreadConfigKeepsTheLimitsOfTheLastRun: the person has mode open, and
// the next start does not read the file.
func TestAnUnreadConfigKeepsTheLimitsOfTheLastRun(t *testing.T) {
	before, _ := startTestDaemon(t)
	l := before.limitsInForce()
	l.paneRules = rulesOf(config.PermissionsConfig{Mode: "open"}.Resolve())
	before.proposeLimits(l, true)

	cfg := UnreadDaemonConfig(errors.New("line 3 has no value"))
	next := NewDaemon(cfg)
	next.checkGrantsSinceLastRun()
	if next.limitsInForce().limitsAgents() {
		t.Error("the start with a broken file limits agents that mode open does not limit")
	}
	if cfg.ConfigPath == "" || !strings.HasSuffix(cfg.ConfigPath, ".toml") {
		t.Errorf("the daemon does not know its config file: %q", cfg.ConfigPath)
	}
}
