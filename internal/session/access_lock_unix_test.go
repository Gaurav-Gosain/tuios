//go:build linux || darwin

package session

import (
	"cmp"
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

// TestAListFindsTheFileClosedAtEachTry: the daemon opens the locked file for
// itself, and closes it again between the look at the mode and the read of the
// list, at each try. The list names the session as locked. When the file stays
// open at a later try, the list reads it. A file that is closed for another
// reason is not called locked.
func TestAListFindsTheFileClosedAtEachTry(t *testing.T) {
	path, mode := lockedCrew(t)
	t.Cleanup(func() { readSavedFile = os.ReadFile })
	for _, tc := range []struct {
		name          string
		open          os.FileMode
		closed        int
		tries, listed int
		locked        bool
	}{
		{"at each try", 0o400, 5, 5, 1, true},
		{"at four tries", 0o400, 4, 5, 1, false},
		{"for another reason", 0o600, 5, 5, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Chmod(path, tc.open); err != nil {
				t.Fatal(err)
			}
			tries := 0
			readSavedFile = func(name string) ([]byte, error) {
				if tries++; tries > tc.closed {
					return os.ReadFile(name)
				}
				_ = os.Chmod(name, 0)
				defer func() { _ = os.Chmod(name, tc.open) }()
				return os.ReadFile(name)
			}
			infos, err := ListResurrectableInfos()
			if err != nil || len(infos) != tc.listed || tries != tc.tries {
				t.Fatalf("the list after %d tries: %+v, %v", tries, infos, err)
			}
			if tc.listed == 1 && (infos[0].Name != "crew" || infos[0].Locked != tc.locked) {
				t.Errorf("the list: %+v, want locked %v", infos, tc.locked)
			}
			if mode() != tc.open {
				t.Errorf("the list changed the file: mode %o", mode())
			}
		})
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

// TestAPaneGetsItsLostAccessOnlyInTheDialog: after a save that failed, each
// pane starts without access. The note names them. An answer in the dialog
// gives one pane what it had, and the note goes on to the next. No verb from a
// pane gives the access, and no answer from a pane counts.
func TestAPaneGetsItsLostAccessOnlyInTheDialog(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	defer useResurrectionDir(t.TempDir())()
	windows := []WindowState{
		{ID: "shell-1", CustomName: "build"},
		{ID: "agent-1", CustomName: "coder", Grants: []string{"read", "write"}, StartedBy: &PaneRef{Session: "crew", Window: "shell-1"}},
		{ID: "none-1", CustomName: "held", Grants: []string{grantNone}},
		{ID: "logs-1", CustomName: "logs"}, {ID: "web-1", CustomName: "web"}, {ID: "last-1", CustomName: "last"},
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
	start := func() *Daemon {
		t.Helper()
		d := NewDaemon(&DaemonConfig{Version: "test"})
		if err := d.Start(); err != nil {
			t.Fatal(err)
		}
		return d
	}
	start().Stop()
	d := start()
	defer d.Stop()
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	offers := func() (out []AttentionItem) {
		for _, it := range openItems(t, d.attention) {
			if it.Session == "crew" && it.Access != nil {
				out = append(out, it)
			}
		}
		return out
	}
	offered := func(window string) AttentionItem {
		t.Helper()
		var got []AttentionItem
		eventually(t, "the Inbox offers "+window, 10*time.Second*testDeadlineScale, func() bool {
			got = offers()
			return len(got) == 1 && got[0].Window == window
		})
		return got[0]
	}
	from := ""
	d.setApprovalPeer(func(*connState) (bool, string) { return from != "", from })
	nonce := attachTUI(t, sp, "crew").HumanNonce()
	call := func(pane, verb string, params map[string]any) map[string]any {
		from = pane
		defer func() { from = "" }()
		return callVerb(t, dialVerb(t, sp), verb, params)
	}
	answer := func(it AttentionItem, word string) map[string]any {
		return map[string]any{"request_id": it.RequestID, "answer": word, "human_nonce": nonce, "upgrade_dialog": true}
	}
	holding := func(want map[string]string) {
		t.Helper()
		for _, w := range windows {
			if g, _ := d.manager.grants.effective(w.ID); g.String() != cmp.Or(want[w.ID], grantNone) {
				t.Errorf("%s holds %s, want %s", w.ID, g, cmp.Or(want[w.ID], grantNone))
			}
		}
	}

	it := offered("shell-1")
	for _, name := range []string{"build", "coder", "logs", "web", "last"} {
		if !strings.Contains(it.Summary, name) {
			t.Errorf("the note does not name %s: %q", name, it.Summary)
		}
	}
	if strings.Contains(it.Summary, "held") || len(it.Summary) > attentionMaxSummary {
		t.Errorf("the note: %q", it.Summary)
	}
	bare := answer(it, giveAccessYes)
	delete(bare, "upgrade_dialog")
	crew := func(more map[string]any) map[string]any { more["session"] = "crew"; return more }
	for _, try := range []struct {
		pane, verb string
		params     map[string]any
	}{
		{"agent-1", "answer-ask", answer(it, giveAccessYes)},
		{"shell-1", "answer-ask", answer(it, giveAccessYes)},
		{"", "answer-ask", bare},
		{"shell-1", "set-pane-grants", crew(map[string]any{"window": "shell-1", "reset": true})},
		{"agent-1", "set-pane-grants", crew(map[string]any{"window": "agent-1", "grants": []string{"read"}})},
		{"agent-1", "new-window", crew(map[string]any{})},
		{"shell-1", "start-agent", crew(map[string]any{"agent": "sleep 600", "no_wait": true})},
		{"shell-1", "apply-config", map[string]any{}},
	} {
		if e := call(try.pane, try.verb, try.params); e["error"] == nil {
			t.Errorf("%s from %q was not refused: %v", try.verb, try.pane, e)
		}
	}
	holding(nil)

	result(t, call("", "answer-ask", answer(offered("shell-1"), giveAccessYes)))
	it = offered("agent-1")
	holding(map[string]string{"shell-1": "admin"})
	if !strings.Contains(strings.Join(it.Access.Meaning, " "), "read,write") {
		t.Errorf("the dialog does not say what the pane gets: %q", it.Access.Meaning)
	}
	result(t, call("", "answer-ask", answer(it, giveAccessYes)))
	it = offered("logs-1")
	result(t, call("", "answer-ask", answer(it, "No")))
	offered("web-1")
	result(t, call("", "close-window", crew(map[string]any{"window": "web-1"})))
	offered("last-1")
	windows = slices.DeleteFunc(windows, func(w WindowState) bool { return w.ID == "web-1" })
	holding(map[string]string{"shell-1": "admin", "agent-1": "read,write"})
	result(t, call("", "set-pane-grants", crew(map[string]any{"window": "last-1", "grants": []string{"read"}})))
	eventually(t, "the note is gone", 10*time.Second*testDeadlineScale, func() bool { return len(offers()) == 0 })
	holding(map[string]string{"shell-1": "admin", "agent-1": "read,write", "last-1": "read"})
}

// TestTheNoteOfLostAccessFollowsAMovedPane: a pane that moves to another
// session leaves the note of its old one, and the new one offers it. An answer
// in each session gives the access.
func TestTheNoteOfLostAccessFollowsAMovedPane(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	defer useResurrectionDir(t.TempDir())()
	var windows []WindowState
	for _, id := range []string{"one-1", "two-1", "three-1"} {
		windows = append(windows, WindowState{ID: id, CustomName: id, Width: 40, Height: 10})
	}
	for name, ws := range map[string][]WindowState{"crew": windows, "other": {{ID: "here-1", Width: 40, Height: 10}}} {
		if err := SaveSessionForResurrection(&SessionState{Name: name, Windows: ws}); err != nil {
			t.Fatal(err)
		}
	}
	path, _ := getResurrectionPath("crew")
	if !lockSaved(path) {
		t.Fatal("not locked")
	}
	d := NewDaemon(&DaemonConfig{Version: "test"})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer d.Stop()
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	offers := func(crew, other string) map[string]AttentionItem {
		t.Helper()
		var got map[string]AttentionItem
		eventually(t, "the notes offer "+crew+" and "+other, 10*time.Second*testDeadlineScale, func() bool {
			got = map[string]AttentionItem{}
			n := 0
			for _, it := range openItems(t, d.attention) {
				if it.Access != nil {
					got[it.Session] = it
					n++
				}
			}
			return n == len(got) && got["crew"].Window == crew && got["other"].Window == other
		})
		return got
	}
	move := func(id string) {
		t.Helper()
		result(t, callVerb(t, dialVerb(t, sp), "move-window", map[string]any{"session": "crew", "window": id, "to_session": "other"}))
	}
	offers("one-1", "")
	move("one-1")
	offers("two-1", "one-1")
	move("three-1")
	got := offers("two-1", "one-1")
	if strings.Contains(got["crew"].Summary, "three") || !strings.Contains(got["other"].Summary, "three") {
		t.Errorf("the notes: %q and %q", got["crew"].Summary, got["other"].Summary)
	}
	for _, name := range []string{"crew", "other"} {
		result(t, callVerb(t, dialVerb(t, sp), "answer-ask", map[string]any{
			"request_id": got[name].RequestID, "answer": giveAccessYes, "upgrade_dialog": true, "human_nonce": attachTUI(t, sp, name).HumanNonce(),
		}))
	}
	offers("", "three-1")
	eventually(t, "the panes one-1 and two-1 have their access", 10*time.Second*testDeadlineScale, func() bool {
		one, _ := d.manager.grants.effective("one-1")
		two, _ := d.manager.grants.effective("two-1")
		return one == GrantAdmin && two == GrantAdmin
	})
	if g, _ := d.manager.grants.effective("three-1"); g != 0 {
		t.Errorf("three-1 holds %s, want none", g)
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
