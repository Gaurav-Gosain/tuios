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

// TestAFailedLateSyncIsTriedAgain: the flush after an upgrade fails. The saver
// owes it until it worked, waits between the tries, and has no timer after.
func TestAFailedLateSyncIsTriedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	synctest.Test(t, func(t *testing.T) {
		syncs := countSyncs(t)
		f := &fileSaver{}
		f.stopSyncing()
		f.save(path, []byte("new"))
		f.wait()
		repair := breakPath(t, path)
		f.syncAgain()
		f.wait()
		if !f.owed || f.again.pause != syncRetryFirst {
			t.Fatalf("owed %v, the next try after %v", f.owed, f.again.pause)
		}
		time.Sleep(syncRetryFirst)
		synctest.Wait()
		f.wait()
		if !f.owed || f.again.pause != 2*syncRetryFirst {
			t.Fatalf("after the second failure: owed %v, the next try after %v", f.owed, f.again.pause)
		}
		repair()
		if *syncs != 0 {
			t.Fatalf("setup: %d fsyncs of a broken path", *syncs)
		}
		time.Sleep(2 * syncRetryFirst)
		synctest.Wait()
		f.wait()
		if f.owed || *syncs == 0 || f.again.timer != nil || f.again.pause != 0 {
			t.Errorf("owed %v after %d fsyncs, timer %v", f.owed, *syncs, f.again.timer)
		}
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
		s.syncState()
		if !s.syncOwed.Load() || s.again.pause != syncRetryFirst {
			t.Fatalf("owed %v, the next try after %v", s.syncOwed.Load(), s.again.pause)
		}
		repair()
		time.Sleep(syncRetryFirst)
		synctest.Wait()
		if s.syncOwed.Load() || *syncs == 0 || s.again.timer != nil {
			t.Errorf("owed %v after %d fsyncs, timer %v", s.syncOwed.Load(), *syncs, s.again.timer)
		}
	})
}
