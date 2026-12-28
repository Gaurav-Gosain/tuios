package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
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
