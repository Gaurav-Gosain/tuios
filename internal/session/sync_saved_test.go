package session

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

func countSyncs(t *testing.T) *atomic.Int32 {
	t.Helper()
	n := new(atomic.Int32)
	t.Cleanup(atomicfile.BeforeSync(func() { n.Add(1) }))
	return n
}

func skipWithoutFileModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs file modes that hold the owner back")
	}
}

// TestALockMadeDuringAnUpgradeReachesTheDisk: a lock is made while nothing may
// wait for the disk, and the write after it fails. When the upgrade is put
// back, the lock is flushed, and its mode is still 0.
func TestALockMadeDuringAnUpgradeReachesTheDisk(t *testing.T) {
	skipWithoutFileModes(t)
	path := filepath.Join(t.TempDir(), "access.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		syncs := countSyncs(t)
		f := &fileSaver{
			write: func(string, []byte) error { return errors.New("disk full") },
			lock:  func(p string, _ []byte, sync bool) bool { return lockSavedFile(p, sync) },
		}
		f.stopSyncing()
		f.save(path, []byte("new"))
		f.wait()
		if n := syncs.Load(); !f.isLocked() || !f.owed || n != 0 {
			t.Fatalf("setup: locked %v, owed %v, %d fsyncs", f.isLocked(), f.owed, n)
		}
		f.syncAgain()
		f.wait()
		if n := syncs.Load(); !f.isLocked() || f.owed || n == 0 {
			t.Errorf("locked %v, owed %v after %d fsyncs", f.isLocked(), f.owed, n)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0 {
			t.Errorf("the lock is %v, %v", info.Mode(), err)
		}
	})
}

// TestTheNextDaemonFlushesALock: an upgrade hands a locked file to the next
// daemon, which has no open handle of it.
func TestTheNextDaemonFlushesALock(t *testing.T) {
	skipWithoutFileModes(t)
	path := filepath.Join(t.TempDir(), "access.json")
	if err := errors.Join(os.WriteFile(path, []byte("old"), 0o600), os.Chmod(path, 0)); err != nil {
		t.Fatal(err)
	}
	syncs := countSyncs(t)
	f := &fileSaver{}
	f.syncLater(path)
	f.wait()
	if n := syncs.Load(); f.owed || n != 2 {
		t.Errorf("owed %v after %d fsyncs, want one of the file and one of its folder", f.owed, n)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0 {
		t.Errorf("the lock is %v, %v", info.Mode(), err)
	}
}

// TestASessionLockMadeDuringAnUpgradeIsOwed: access is taken away during an
// upgrade, the state file is locked, and the save after it fails.
func TestASessionLockMadeDuringAnUpgradeIsOwed(t *testing.T) {
	skipWithoutFileModes(t)
	f := newAccessFixture(t)
	if !f.seeded() || !f.sess.persistNow() {
		t.Fatal("seed")
	}
	path, err := getResurrectionPath(f.sess.Name())
	if err != nil {
		t.Fatal(err)
	}
	f.sess.noSync.Store(true)
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o700) })
	saved, locked := f.sess.persistTaken(func(bool) {})
	if saved || !locked || !f.sess.syncOwed.Load() {
		t.Fatalf("saved %v, locked %v, owed %v", saved, locked, f.sess.syncOwed.Load())
	}
	syncs := countSyncs(t)
	f.sess.noSync.Store(false)
	f.sess.syncState()
	if n := syncs.Load(); f.sess.syncOwed.Load() || n == 0 {
		t.Errorf("owed %v after %d fsyncs", f.sess.syncOwed.Load(), n)
	}
}
