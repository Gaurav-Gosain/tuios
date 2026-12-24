package session

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

const slowDiskWait = 30 * time.Second

func lockBy(mu *sync.Mutex, deadline time.Time) bool {
	for !mu.TryLock() {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Unlock()
	return true
}

func (d *Daemon) stopSyncing(sessions []*Session, deadline time.Time) (busy []string) {
	files := d.storeFiles()
	for _, f := range files {
		f.file.stopSyncing()
	}
	d.log.stopSyncing()
	for _, sess := range sessions {
		sess.noSync.Store(true)
	}
	for _, sess := range sessions {
		if !sess.syncDoneBy(deadline) {
			busy = append(busy, "session "+sess.Name())
		}
	}
	slices.Sort(busy)
	if !d.log.syncDoneBy(deadline) {
		busy = append(busy, messageLogWhat)
	}
	for _, f := range files {
		if !f.file.syncDoneBy(deadline) && !slices.Contains(busy, f.what) {
			busy = append(busy, f.what)
		}
	}
	return busy
}

func (d *Daemon) syncAgain() {
	d.log.syncAgain()
	for _, f := range d.storeFiles() {
		f.file.syncAgain()
	}
	for _, sess := range d.manager.AllSessions() {
		sess.noSync.Store(false)
		if sess.syncOwed.Load() {
			go sess.syncState()
		}
	}
}

func (d *Daemon) syncInheritedSaves() {
	for _, f := range d.storeFiles() {
		f.file.syncLater(f.path)
	}
	for _, sess := range d.manager.AllSessions() {
		go sess.syncState()
	}
}

func (d *Daemon) savesReadyForUpgrade(deadline time.Time) error {
	if busy := d.stopSyncing(d.manager.AllSessions(), deadline); len(busy) > 0 {
		return slowDiskRefusal(busy)
	}
	d.attention.submit(false)
	d.reviewNotes.submit(false)
	if !d.requiredSavesReady(deadline) {
		return d.saveRefusal()
	}
	d.attention.file.savedBy(deadline)
	d.reviewNotes.file.savedBy(deadline)
	return nil
}

func slowDiskRefusal(what []string) error {
	return errors.New("the disk is too slow. TUIOS still saves " + strings.Join(what, ", ") + ". Wait until the disk is less busy. Then run the upgrade again")
}

func (d *Daemon) saveRefusal() error {
	if !d.configMu.TryLock() {
		return slowDiskRefusal([]string{"the config file"})
	}
	d.configMu.Unlock()
	what := d.unsavedAtStop(d.manager.AllSessions())
	if len(what) == 0 {
		return errHandoffSave
	}
	return errors.New("TUIOS cannot save " + strings.Join(what, ", ") + ". Make sure that the disk has free space and that TUIOS can write to it. Then run the upgrade again")
}
