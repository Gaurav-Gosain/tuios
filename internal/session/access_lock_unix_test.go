//go:build linux || darwin

package session

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func sameChange(a, b os.FileInfo) bool {
	return changeTime(a.Sys().(*syscall.Stat_t)) == changeTime(b.Sys().(*syscall.Stat_t))
}

func lockedCrew(t *testing.T) (path string, mode func() os.FileMode) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root opens a locked file")
	}
	t.Cleanup(useResurrectionDir(t.TempDir()))
	if err := SaveSessionForResurrection(&SessionState{Name: "crew", Windows: []WindowState{{ID: "a", Title: "kept", Grants: []string{"admin"}}}}); err != nil {
		t.Fatal(err)
	}
	path, _ = getResurrectionPath("crew")
	if !lockSaved(path) {
		t.Fatal("the file was not locked")
	}
	return path, func() os.FileMode {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
}

// TestAListDoesNotOpenALockedFile: tuios ls and tuios resurrect read the saved
// sessions without the daemon. They name the locked session and leave its file
// as it is.
func TestAListDoesNotOpenALockedFile(t *testing.T) {
	path, mode := lockedCrew(t)
	before, _ := os.Stat(path)
	infos, err := ListResurrectableInfos()
	if err != nil || len(infos) != 1 || infos[0].Name != "crew" || !infos[0].Locked {
		t.Errorf("the list lost the locked session: %+v, %v", infos, err)
	}
	if _, err := LoadResurrectionState("crew"); !errors.Is(err, errSavedLocked) {
		t.Errorf("a read outside the daemon gives %v", err)
	}
	after, _ := os.Stat(path)
	if mode() != 0 || !sameChange(before, after) {
		t.Errorf("a list changed the file: mode %o", mode())
	}
}

// TestReadsAtOnceKeepTheLockAndTheLayout: lists run while the daemon restores
// the same locked session more than once.
func TestReadsAtOnceKeepTheLockAndTheLayout(t *testing.T) {
	_, mode := lockedCrew(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				st, dropped, err := loadResurrectionState("crew", true)
				if err != nil || !dropped || len(st.Windows) != 1 || st.Windows[0].Title != "kept" || !slices.Equal(st.Windows[0].Grants, []string{grantNone}) {
					t.Errorf("the daemon read %+v, dropped %v: %v", st, dropped, err)
					return
				}
			}
		})
		wg.Go(func() {
			for range 200 {
				infos, err := ListResurrectableInfos()
				if err != nil || len(infos) != 1 {
					t.Errorf("the list lost the session: %+v, %v", infos, err)
					return
				}
			}
		})
	}
	wg.Wait()
	if mode() != 0 {
		t.Errorf("the file is open again: mode %o", mode())
	}
}

// TestTwoProcessesReadALockedSession: two processes that restore the same
// locked session at once wait for each other, and both get the layout. When one
// stays in the read, the other says that the file is locked and changes nothing.
func TestTwoProcessesReadALockedSession(t *testing.T) {
	read := func() error {
		st, dropped, err := loadResurrectionState("crew", true)
		if err != nil || !dropped || len(st.Windows) != 1 || st.Windows[0].Title != "kept" {
			return fmt.Errorf("read %+v, dropped %v: %w", st, dropped, err)
		}
		return nil
	}
	if dir := os.Getenv("TUIOS_TEST_READ_BOTH"); dir != "" {
		defer useResurrectionDir(dir)()
		failed := 0
		for range 300 {
			if err := read(); err != nil {
				failed++
				t.Log(err)
			}
		}
		if failed > 0 {
			t.Errorf("%d of 300 reads failed", failed)
		}
		return
	}
	path, mode := lockedCrew(t)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestTwoProcessesReadALockedSession$")
			cmd.Env = append(os.Environ(), "TUIOS_TEST_READ_BOTH="+filepath.Dir(path))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v: %.600s", err, out)
			}
		})
	}
	wg.Wait()
	if mode() != 0 {
		t.Errorf("the file is open again: mode %o", mode())
	}
	release, err := holdSavedDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	if err := read(); !errors.Is(err, errSavedLocked) {
		t.Errorf("a read beside a process that stays in the read gives %v", err)
	}
	if after, _ := os.Stat(path); !sameChange(before, after) {
		t.Error("the refused read changed the file")
	}
	release()
	if err := read(); err != nil {
		t.Errorf("the layout is lost: %v", err)
	}
}

// TestAKillDuringTheReadKeepsTheLock: a process that restores the session is
// killed again and again. The file never gives its access back.
func TestAKillDuringTheReadKeepsTheLock(t *testing.T) {
	if dir := os.Getenv("TUIOS_TEST_READ_LOCKED"); dir != "" {
		defer useResurrectionDir(dir)()
		for {
			_, _, _ = loadResurrectionState("crew", true)
		}
	}
	path, mode := lockedCrew(t)
	between := 0
	for i := range 30 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAKillDuringTheReadKeepsTheLock$")
		cmd.Env = append(os.Environ(), "TUIOS_TEST_READ_LOCKED="+filepath.Dir(path))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		before, _ := os.Stat(path)
		waitUntil(t, func() bool {
			now, err := os.Stat(path)
			return err == nil && !sameChange(before, now)
		}, "the process did not read the file")
		for range i * 1000 {
			_ = mode()
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if mode() != 0 {
			between++
		}
		if m := mode(); m&0o200 != 0 {
			t.Fatalf("the kill left the file open: mode %o", m)
		}
		if st, dropped, err := loadResurrectionState("crew", true); err != nil || !dropped || !slices.Equal(st.Windows[0].Grants, []string{grantNone}) || mode() != 0 {
			t.Fatalf("after the kill: %+v, dropped %v, mode %o: %v", st, dropped, mode(), err)
		}
	}
	t.Logf("%d of 30 kills came between the two mode changes", between)
}

// TestAFileThatTuiosCannotWriteGivesDoubt: the file has the write bit of its
// owner, and this process cannot write to it.
func TestAFileThatTuiosCannotWriteGivesDoubt(t *testing.T) {
	const path = "/etc/passwd"
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0o600 != 0o600 || os.Geteuid() == 0 {
		t.Skip("no such file here")
	}
	for _, unlock := range []bool{false, true} {
		if data, doubt, err := readSaved(path, unlock); err != nil || len(data) == 0 || !doubt {
			t.Errorf("unlock %v: %d bytes, doubt %v, %v", unlock, len(data), doubt, err)
		}
	}
}

// TestAReadDoesNotWriteAnOldState: the state holds a launch that tuios cleans.
// The daemon writes the clean state over a good file. It does not write over a
// locked one, because an older version could open the new file, and a list
// writes nothing.
func TestAReadDoesNotWriteAnOldState(t *testing.T) {
	_, mode := lockedCrew(t)
	seed := func() []byte {
		if err := SaveSessionForResurrection(&SessionState{Name: "crew", Windows: []WindowState{{
			ID: "a", AgentFlags: &KeptFlags{Harness: "claude-code", Flags: []string{"--dangerous-made-up", "x"}},
		}}}); err != nil {
			t.Fatal(err)
		}
		path, _ := getResurrectionPath("crew")
		data, _ := os.ReadFile(path)
		return data
	}
	path, _ := getResurrectionPath("crew")
	before := seed()
	if _, err := LoadResurrectionState("crew"); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); !slices.Equal(before, after) {
		t.Error("a list wrote the file")
	}
	if !lockSaved(path) {
		t.Fatal("not locked")
	}
	if _, dropped, err := loadResurrectionState("crew", true); err != nil || !dropped || mode() != 0 {
		t.Errorf("the locked file was written: dropped %v, mode %o, %v", dropped, mode(), err)
	}
	seed()
	if _, _, err := loadResurrectionState("crew", true); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); slices.Equal(before, after) {
		t.Error("the state had nothing to clean, so this proves less")
	}
}

// TestAnUpgradeWaitsForAFailedSessionSave: the folder of the sessions takes no
// writes and the folder of the access list does.
func TestAnUpgradeWaitsForAFailedSessionSave(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("a", GrantRead)
	if !f.seeded() || !f.sess.persistNow() || !f.d.requiredSavesReady(time.Now().Add(time.Minute)) {
		t.Fatal("seed")
	}
	dir := getResurrectionDir()
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	res := result(t, f.person("set-pane-grants", map[string]any{"session": "crew", "window": pane, "grants": []string{"read"}}))
	if res["warning"] == nil {
		t.Skip("the folder still takes writes")
	}
	if f.d.requiredSavesReady(time.Now().Add(time.Minute)) {
		t.Error("the upgrade goes on without the saved session")
	}
	_ = os.Chmod(dir, 0o700)
	if !f.d.requiredSavesReady(time.Now().Add(time.Minute)) {
		t.Error("the upgrade does not go on after the repair")
	}
}

// TestTheInboxGivesThePersonsPanesTheirAccessAgain: after a save that failed
// and a restart, one answer at an attached client gives the default access back
// to the panes of the person, and to no agent, no pane that an agent started
// and no pane with a list of its own. A pane cannot give the answer.
func TestTheInboxGivesThePersonsPanesTheirAccessAgain(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	defer useResurrectionDir(t.TempDir())()
	ref := &PaneRef{Session: "crew", Window: "agent"}
	windows := []WindowState{
		{ID: "shell-1", CustomName: "build", ByPerson: true}, {ID: "shell-2", CustomName: "logs", ByPerson: true},
		{ID: "agent", AgentHarness: "claude-code", AgentSessionID: "c1", ByPerson: true},
		{ID: "child", StartedBy: ref}, {ID: "limited", Grants: []string{"read"}, ByPerson: true},
		{ID: "unknown", CustomName: "unknown"},
	}
	for i := range windows {
		windows[i].Width, windows[i].Height = 40, 10
	}
	if err := SaveSessionForResurrection(&SessionState{Name: "crew", Windows: windows}); err != nil {
		t.Fatal(err)
	}
	path, _ := getResurrectionPath("crew")
	if !lockSaved(path) {
		t.Fatal("not locked")
	}
	start := func() (*Daemon, string, *AttentionItem) {
		t.Helper()
		d := NewDaemon(&DaemonConfig{Version: "test"})
		if err := d.Start(); err != nil {
			t.Fatal(err)
		}
		var found *AttentionItem
		for _, it := range openItems(t, d.attention) {
			if it.Session == "crew" && it.Access != nil && it.Access.Kind == AccessRestore {
				found = &it
			} else if it.Session == "crew" && it.Name == "Saved access" {
				t.Errorf("a second entry says the same: %+v", it)
			}
		}
		sp, err := GetSocketPath()
		if err != nil {
			t.Fatal(err)
		}
		return d, sp, found
	}
	first, _, it := start()
	first.Stop()
	if it == nil || it.Session != "crew" {
		t.Fatalf("the Inbox offers %+v", it)
	}
	d, sp, it := start()
	defer d.Stop()
	if it == nil {
		t.Fatal("the offer is gone after a second restart")
	}
	meaning := it.Access.Who
	for word, want := range map[string]bool{"build (": true, "logs (": true, "agent)": false, "child": false, "limited": false, "unknown": false} {
		if strings.Contains(meaning, word) != want {
			t.Errorf("the offer names %q: %v in %q", word, !want, meaning)
		}
	}
	holds := func(id string) Grants { g, _ := d.manager.grants.effective(id); return g }
	say := func(from string, nonce string) map[string]any {
		d.setApprovalPeer(func(*connState) (bool, string) { return from != "", from })
		return callVerb(t, dialVerb(t, sp), "answer-ask", map[string]any{
			"request_id": it.RequestID, "answer": "Yes", "human_nonce": nonce, "upgrade_dialog": true,
		})
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	nonce := attachTUI(t, sp, "crew").HumanNonce()
	if e := say("shell-1", ""); e["error"] == nil {
		t.Error("a pane gave itself the access")
	}
	if g := holds("shell-1"); g != 0 {
		t.Fatalf("before the answer a pane holds %v", g)
	}
	result(t, say("", nonce))
	eventually(t, "the panes of the person hold the default", 10*time.Second*testDeadlineScale, func() bool {
		return holds("shell-1").Has(GrantAdmin) && holds("shell-2").Has(GrantAdmin)
	})
	for _, id := range []string{"agent", "child", "limited", "unknown"} {
		if g := holds(id); g != 0 {
			t.Errorf("%s holds %v", id, g)
		}
	}
	if d.attention.offersAccess("crew") || len(droppedPanes(d.manager.GetSession("crew").GetState())) != 0 {
		t.Error("the offer stays after the answer")
	}
}

// TestAStopSaysWhatWasNotSaved: kill-server reads what the daemon left beside
// its socket. A stop that saved everything leaves nothing.
func TestAStopSaysWhatWasNotSaved(t *testing.T) {
	for _, broken := range []bool{false, true} {
		f := newAccessFixture(t)
		if !f.seeded() || !f.sess.persistNow() {
			t.Fatal("seed")
		}
		dir := getResurrectionDir()
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		if broken {
			_ = os.Chmod(dir, 0o500)
		}
		f.d.Stop()
		_ = os.Chmod(dir, 0o700)
		got := TakeUnsavedNote(f.sp)
		if broken != slices.Contains(got, "session crew") || !broken && len(got) != 0 {
			t.Errorf("broken disk %v: not saved: %q", broken, got)
		}
		if TakeUnsavedNote(f.sp) != nil {
			t.Error("the note stays")
		}
	}
}
