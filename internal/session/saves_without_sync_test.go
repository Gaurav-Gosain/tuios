package session

import (
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

func blockSyncs(t *testing.T) (started <-chan struct{}, release func(), count *atomic.Int32) {
	t.Helper()
	begin, open := make(chan struct{}, 64), make(chan struct{})
	count = &atomic.Int32{}
	undo := atomicfile.BeforeSync(func() {
		count.Add(1)
		select {
		case begin <- struct{}{}:
		default:
		}
		<-open
	})
	var released atomic.Bool
	release = func() {
		if released.CompareAndSwap(false, true) {
			close(open)
		}
	}
	t.Cleanup(func() { release(); undo() })
	return begin, release, count
}

func awaitSync(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(time.Minute):
		t.Fatal("no write reached the disk")
	}
}

// TestAnUpgradeSavesWithoutTheDisk: the disk answers no fsync at all. A change
// made while the upgrade starts is in its file for the next daemon, and the
// fsync that was left out comes once the upgrade is put back.
func TestAnUpgradeSavesWithoutTheDisk(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	d := NewDaemon(&DaemonConfig{})
	started, release, count := blockSyncs(t)
	if err := d.savesReadyForUpgrade(time.Now().Add(slowDiskWait)); err != nil {
		t.Fatal(err)
	}
	for _, f := range d.storeFiles() {
		f.file.save(f.path, []byte("[]"))
	}
	if !d.prepareSavedState() {
		t.Fatalf("the upgrade waits for the disk: %v", d.saveRefusal())
	}
	for _, f := range d.storeFiles() {
		f.file.wait()
		if data, err := os.ReadFile(f.path); err != nil || string(data) != "[]" {
			t.Errorf("the next daemon reads %q, %v for %s", data, err, f.what)
		}
	}
	if n := count.Load(); n != 0 {
		t.Errorf("%d fsyncs ran during the upgrade", n)
	}
	d.syncAgain()
	awaitSync(t, started)
	release()
	for _, f := range d.storeFiles() {
		f.file.wait()
	}
	if n := count.Load(); n != int32(2*len(d.storeFiles())) {
		t.Errorf("%d fsyncs after the upgrade was put back, want one for each file and its folder", n)
	}
}

// TestAnUpgradeWaitsForASyncInProgress: a write that already waits for the
// disk holds the upgrade until the disk answers. The refusal names the file.
func TestAnUpgradeWaitsForASyncInProgress(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	d := NewDaemon(&DaemonConfig{})
	started, release, _ := blockSyncs(t)
	d.dispatch.file.save(dispatchPath(), []byte("old"))
	awaitSync(t, started)
	d.dispatch.file.save(dispatchPath(), []byte("new"))
	err := d.savesReadyForUpgrade(time.Now().Add(50 * time.Millisecond))
	if err == nil || !strings.Contains(err.Error(), "the disk is too slow") || !strings.Contains(err.Error(), "the task queue") {
		t.Fatalf("the refusal does not say what is slow: %v", err)
	}
	time.AfterFunc(100*time.Millisecond, release)
	if err := d.savesReadyForUpgrade(time.Now().Add(slowDiskWait)); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dispatchPath()); string(data) != "new" {
		t.Errorf("the next daemon reads %q", data)
	}
}

// TestAnUpgradeSaysWhatADiskRefused: a full disk is no slow disk.
func TestAnUpgradeSaysWhatADiskRefused(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	d.dispatch.file.write = func(string, []byte) error { return errors.New("disk full") }
	d.dispatch.file.save("dispatch", nil)
	began := time.Now()
	err := d.savesReadyForUpgrade(began.Add(slowDiskWait))
	if err == nil || !strings.Contains(err.Error(), "TUIOS cannot save the task queue") {
		t.Fatalf("the refusal: %v", err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("a full disk held the upgrade for %s", took)
	}
}

// TestASessionSavesWithoutTheDiskDuringAnUpgrade: taking access away saves the
// session with an fsync. During an upgrade it does not wait for one.
func TestASessionSavesWithoutTheDiskDuringAnUpgrade(t *testing.T) {
	f := newAccessFixture(t)
	if !f.seeded() || !f.sess.persistNow() {
		t.Fatal("seed")
	}
	if err := f.d.savesReadyForUpgrade(time.Now().Add(slowDiskWait)); err != nil {
		t.Fatal(err)
	}
	started, release, count := blockSyncs(t)
	saved := make(chan bool, 1)
	go func() {
		ok, locked := f.sess.persistTaken(func(bool) {})
		saved <- ok && locked
	}()
	select {
	case ok := <-saved:
		if !ok || count.Load() != 0 {
			t.Errorf("saved %v with %d fsyncs", ok, count.Load())
		}
	case <-time.After(30 * time.Second):
		t.Error("the save waits for the disk")
	}
	f.d.syncAgain()
	awaitSync(t, started)
	release()
}

// TestAStopOnASlowDiskLosesNothing: the disk answers after the time that a
// stop gives a normal save. The last change is still in the file.
func TestAStopOnASlowDiskLosesNothing(t *testing.T) {
	f := newAccessFixture(t)
	if !f.seeded() {
		t.Fatal("seed")
	}
	started, release, _ := blockSyncs(t)
	f.d.dispatch.file.save(dispatchPath(), []byte("old"))
	awaitSync(t, started)
	f.d.dispatch.file.save(dispatchPath(), []byte("new"))
	time.AfterFunc(saveReplyWait+time.Second, release)
	f.d.Stop()
	if data, _ := os.ReadFile(dispatchPath()); string(data) != "new" {
		t.Errorf("after the stop the file holds %q", data)
	}
	if got := TakeUnsavedNote(f.sp); len(got) != 0 {
		t.Errorf("not saved: %q", got)
	}
}
