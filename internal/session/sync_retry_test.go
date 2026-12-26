package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func breakPath(t *testing.T, path string) (repair func()) {
	t.Helper()
	kept := path + ".kept"
	if err := errors.Join(os.Rename(path, kept), os.Symlink(filepath.Base(path), path)); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.Remove(path), os.Rename(kept, path)); err != nil {
			t.Error(err)
		}
	}
}

func checkSyncRetry(t *testing.T, owed bool, again syncRetry, want time.Duration) {
	t.Helper()
	pending := want != 0
	if owed != pending || again.pause != want || (again.timer != nil) != pending {
		t.Fatalf("owed %v, timer set %v, retry delay %v, want %v", owed, again.timer != nil, again.pause, want)
	}
}

func checkRetriedFile(t *testing.T, path, want string, syncs int32) {
	t.Helper()
	if syncs != 2 {
		t.Errorf("got %d fsyncs, want one for the file and one for its folder", syncs)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Errorf("read %q, %v, want %q", data, err, want)
	}
}

// TestAFailedLateSyncIsTriedAgain: the flush after an upgrade fails. The saver
// owes it until it worked, waits between the tries, and has no timer after.
func TestAFailedLateSyncIsTriedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	synctest.Test(t, func(t *testing.T) {
		syncs := countSyncs(t)
		f := &fileSaver{}
		check := func(want time.Duration) {
			t.Helper()
			f.wait()
			f.mu.Lock()
			defer f.mu.Unlock()
			checkSyncRetry(t, f.owed, f.again, want)
		}
		f.stopSyncing()
		f.save(path, []byte("new"))
		f.wait()
		repair := breakPath(t, path)
		f.syncAgain()
		check(syncRetryFirst)
		time.Sleep(syncRetryFirst)
		synctest.Wait()
		check(2 * syncRetryFirst)
		if n := syncs.Load(); n != 0 {
			t.Fatalf("setup: %d fsyncs of a broken path", n)
		}
		repair()
		time.Sleep(2 * syncRetryFirst)
		synctest.Wait()
		check(0)
		checkRetriedFile(t, path, "new", syncs.Load())
	})
}

// TestAFailedLateSyncOfASessionIsTriedAgain is the same for the state file of a
// session.
func TestAFailedLateSyncOfASessionIsTriedAgain(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(useResurrectionDir(dir))
	path := filepath.Join(dir, "work.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		syncs := countSyncs(t)
		s := &Session{}
		s.setName("work")
		repair := breakPath(t, path)
		check := func(want time.Duration) {
			t.Helper()
			s.persistMu.Lock()
			defer s.persistMu.Unlock()
			checkSyncRetry(t, s.syncOwed.Load(), s.again, want)
		}
		s.syncState()
		check(syncRetryFirst)
		if n := syncs.Load(); n != 0 {
			t.Fatalf("setup: %d fsyncs of a broken path", n)
		}
		repair()
		time.Sleep(syncRetryFirst)
		synctest.Wait()
		check(0)
		checkRetriedFile(t, path, "{}", syncs.Load())
	})
}
