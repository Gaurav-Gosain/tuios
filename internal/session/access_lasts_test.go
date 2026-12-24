package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTakenAccessDoesNotComeBack takes access away while the state folder is
// read-only, stops the daemon in the normal way, and starts the next one. No
// access may come back, an older version may not read it either, and the person
// is told what was dropped.
func TestTakenAccessDoesNotComeBack(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	for name, repaired := range map[string]bool{"disk repaired before the start": true, "disk still broken at the start": false} {
		t.Run(name, func(t *testing.T) {
			f := newAccessFixture(t)
			dir := getResurrectionDir()
			mode := func(m os.FileMode) {
				_ = os.Chmod(dir, m)
				_ = os.Chmod(filepath.Join(dir, "access"), m)
			}
			t.Cleanup(func() { mode(0o700) })
			extra, grants, lead, listed := f.pane("a", GrantRead), f.pane("b", GrantRead), f.pane("c", GrantRead), f.pane("d", GrantRead)
			set := func(verb, window string, params map[string]any) map[string]any {
				params["session"], params["window"] = "crew", window
				return result(t, f.person(verb, params))
			}
			set("set-pane-grants", extra, map[string]any{"grants": []string{"read"}})
			set("set-pane-grants", grants, map[string]any{"grants": []string{"admin", "respond"}})
			set("set-lead-answers", lead, map[string]any{"allow": []string{"tools"}})
			set("set-lead-answers", listed, map[string]any{"allow": []string{"tools"}})
			id := f.always(extra, "write")
			if !f.seeded() || !f.sess.persistNow() {
				t.Fatal("seed")
			}
			mode(0o500)
			for what, res := range map[string]map[string]any{
				"saved access":            result(t, f.person("remove-access", map[string]any{"id": id})),
				"pane grants":             set("set-pane-grants", grants, map[string]any{"grants": []string{"read"}}),
				"lead answers":            set("set-lead-answers", lead, map[string]any{"allow": []string{"none"}}),
				"lead answers (Settings)": result(t, f.person("remove-access", map[string]any{"id": f.entry(listed, "tools").ID})),
			} {
				text, _ := res["warning"].(string)
				for _, word := range []string{"restart", "older version"} {
					if !strings.Contains(text, word) {
						t.Errorf("%s: the warning does not name %q: %q", what, word, text)
					}
				}
			}
			f.d.Stop()
			for _, path := range []string{accessPath(), filepath.Join(dir, "crew.json")} {
				if data, err := os.ReadFile(path); err == nil && (strings.Contains(string(data), "respond") || strings.Contains(string(data), `"write"`)) {
					t.Errorf("an older version reads the taken access in %s", filepath.Base(path))
				}
			}
			if repaired {
				mode(0o700)
			}
			next := NewDaemon(&DaemonConfig{Version: "test"})
			if err := next.Start(); err != nil {
				t.Fatal(err)
			}
			defer next.Stop()
			if next.manager.GetSession("crew") == nil {
				t.Fatal("the session did not come back")
			}
			for what, w := range map[string]string{"saved access": extra, "pane grants": grants} {
				if g, _ := next.manager.grants.effective(w); g.Has(GrantWrite) || g.Has(GrantRespond) || g.Has(GrantAdmin) {
					t.Errorf("%s came back: %s", what, g.String())
				}
			}
			for what, w := range map[string]string{"lead answers": lead, "lead answers (Settings)": listed} {
				if k := next.manager.grants.leadOf(w); k != 0 {
					t.Errorf("%s came back: %v", what, k.names())
				}
			}
			told := map[string]bool{}
			for _, it := range openItems(t, next.attention) {
				if strings.Contains(it.Summary, "The last access change was not saved") || it.Access != nil && strings.Contains(strings.Join(it.Access.Meaning, " "), "The last access change was not saved") {
					told[it.Session] = true
				}
				if len(it.Summary) >= attentionMaxSummary {
					t.Errorf("the notice is cut: %q", it.Summary)
				}
			}
			if !told["crew"] || !told[""] {
				t.Errorf("the Inbox does not tell the person what was dropped: %v", told)
			}
			for _, e := range next.accessEntries() {
				if e.State == AccessAllowed && e.Window != "" {
					t.Errorf("the list shows access that the pane does not hold: %+v", e)
				}
			}
		})
	}
}

// TestInboxSavesAreJoined: a save flushes the file and its folder, so a save
// every two seconds is one flush a second.
func TestInboxSavesAreJoined(t *testing.T) {
	a, _ := recordingAttention()
	a.load(filepath.Join(t.TempDir(), "items.json"), func(string, string) bool { return true })
	a.file.wait()
	writes := make(chan struct{}, 100)
	a.file.mu.Lock()
	a.file.write = func(string, []byte) error { writes <- struct{}{}; return nil }
	a.file.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		a.noteSessionEvent("work", agentEvent("w1", "working", "errored", "", time.Now().String(), 0, 0))
	}
	if n := len(writes); n < 2 || n > 3 {
		t.Errorf("%d saves in 5 seconds, want one each 2 seconds", n)
	}
	a.submit(false)
	a.file.wait()
	if a.file.pending() {
		t.Error("a save that is asked for at once did not run")
	}
}

// TestASlowInboxSaveDoesNotHoldThePane: while the disk does not answer, a key
// reaches the pane and its output comes back.
func TestASlowInboxSaveDoesNotHoldThePane(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	started, _, _ := holdWrites(t, &f.d.attention.file)
	f.d.attention.noteConfigNotice("a test", "one")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the Inbox was not saved")
	}
	began := time.Now()
	f.d.attention.noteConfigNotice("a test", "two")
	result(t, f.person("send-text", map[string]any{"session": "crew", "window": pane, "text": "echo ke''y-$((40+2))\n"}))
	f.until("the pane shows the output", func() bool {
		res := result(t, f.person("capture-pane", map[string]any{"session": "crew", "window": pane}))
		return strings.Contains(string(mustJSON(res)), "key-42")
	})
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("the key took %v", took)
	}
}
