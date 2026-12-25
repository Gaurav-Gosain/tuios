package session

import (
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

type fileSaver struct {
	mu           sync.Mutex
	path         string
	data         []byte
	asked, saved uint64
	busy         chan struct{}
	write        func(path string, data []byte) error
	lock         func(path string, data []byte, sync bool) bool
	locked       bool
	noSync       bool
	syncing      bool
	owed         bool
	again        syncRetry
}

func (f *fileSaver) save(path string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.path, f.data, f.locked = path, data, false
	f.asked++
	f.startLocked()
}

func (f *fileSaver) startLocked() {
	if f.busy == nil {
		f.busy = make(chan struct{})
		go f.run()
	}
}

func (f *fileSaver) stopSyncing() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.noSync = true
}

func (f *fileSaver) syncAgain() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.noSync = false
	if f.owed {
		f.startLocked()
	}
}

func (f *fileSaver) retrySync() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owed && !f.noSync {
		f.startLocked()
	}
}

func (f *fileSaver) syncLater(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.path == "" {
		f.path = path
	}
	f.owed = true
	if !f.noSync {
		f.startLocked()
	}
}

func (f *fileSaver) syncDoneBy(deadline time.Time) bool {
	late := time.NewTimer(time.Until(deadline))
	defer late.Stop()
	for {
		f.mu.Lock()
		busy, syncing := f.busy, f.syncing
		f.mu.Unlock()
		if busy == nil || !syncing {
			return true
		}
		select {
		case <-busy:
		case <-late.C:
			return false
		}
	}
}

func (f *fileSaver) run() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.busy != nil {
		path, data, write, lock, n, sync := f.path, f.data, f.write, f.lock, f.asked, !f.noSync
		fresh, owed := f.saved != n, f.owed
		f.data, f.syncing, f.owed = nil, sync, false
		f.mu.Unlock()
		if fresh && lock != nil {
			locked := lock(path, data, sync)
			owed = owed || locked != sync
			f.mu.Lock()
			f.locked = locked && f.asked == n
			f.mu.Unlock()
		}
		if write == nil {
			write = func(path string, data []byte) error { return atomicfile.WritePrivate(path, data, sync) }
		}
		var err error
		if fresh {
			if err = write(path, data); err == nil {
				owed = !sync
			} else {
				LogError("Failed to save %s: %v", path, err)
			}
		}
		if sync && owed {
			serr := syncSaved(path)
			owed = serr != nil
			if owed {
				LogError("Failed to write %s to the disk: %v", path, serr)
			}
		}
		f.mu.Lock()
		if err == nil {
			f.saved = n
		} else if f.asked == n {
			f.data = data
		}
		f.owed = f.owed || owed
		f.syncing = false
		close(f.busy)
		f.busy = nil
		failed := sync && owed
		switch {
		case f.asked != n || f.owed && !f.noSync && !failed:
			f.busy = make(chan struct{})
		case failed:
			f.again.later(f.retrySync)
		case !f.owed:
			f.again.done()
		}
	}
}

func (f *fileSaver) savedBy(deadline time.Time) bool {
	late := time.NewTimer(time.Until(deadline))
	defer late.Stop()
	f.mu.Lock()
	defer f.mu.Unlock()
	for want := f.asked; f.saved < want; {
		busy := f.busy
		if busy == nil {
			return false
		}
		f.mu.Unlock()
		inTime := true
		select {
		case <-busy:
		case <-late.C:
			inTime = false
		}
		f.mu.Lock()
		if !inTime {
			return f.saved >= want
		}
	}
	return true
}

func (f *fileSaver) wait() {
	for {
		f.mu.Lock()
		busy := f.busy
		f.mu.Unlock()
		if busy == nil {
			return
		}
		<-busy
	}
}

func (f *fileSaver) retry() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saved < f.asked {
		f.startLocked()
	}
}

func (f *fileSaver) pending() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saved != f.asked
}

func (d *Daemon) waitSaves() bool {
	return d.waitForSaves(time.Now().Add(saveReplyWait), &d.attention.file, &d.reviewNotes.file)
}

func (d *Daemon) waitForSaves(deadline time.Time, extra ...*fileSaver) bool {
	ok := d.conversations.addedBy(deadline)
	files := []*fileSaver{&d.access.file, &d.access.allowed, &d.dispatch.file, &d.conversations.file, &d.outbox.file, &d.closedFile}
	files = append(files, extra...)
	for _, f := range files {
		f.retry()
	}
	for _, f := range files {
		if !f.savedBy(deadline) {
			ok = false
		}
	}
	ok = d.log.savedBy(deadline) && ok
	for ok && slices.ContainsFunc(files, (*fileSaver).pending) {
		for _, f := range files {
			ok = ok && f.savedBy(deadline)
		}
	}
	return ok
}

const (
	saveReplyWait   = 2 * time.Second
	takenAwayLocked = "The access is gone and stays gone, but tuios cannot save the new state yet. Check the disk. If tuios restarts before that, other panes can lose access too, and an older version may not restore the session."
	takenAwayUnsafe = "The change holds only until tuios stops. tuios cannot save it, so the access can come back after a restart, a crash, a reboot or a downgrade. Repair the disk, then take the access away again."
)

func (f *fileSaver) isLocked() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locked
}

func (d *Daemon) takenAwayWarning(sess *Session) string {
	deadline := time.Now().Add(saveReplyWait)
	type outcome struct{ saved, locked bool }
	state := make(chan outcome, 1)
	locked := make(chan bool, 1)
	if sess == nil {
		state <- outcome{true, true}
	} else {
		save := func() {
			var o outcome
			o.saved, o.locked = sess.persistTaken(func(ok bool) { locked <- ok })
			state <- o
		}
		if !d.goTracked(save) {
			go save()
		}
	}
	file := &d.access.file
	saved := file.savedBy(deadline)
	safe := saved || file.isLocked()
	if !d.closedFile.savedBy(deadline) {
		saved, safe = false, false
	}
	select {
	case o := <-state:
		saved, safe = saved && o.saved, safe && (o.saved || o.locked)
	case <-time.After(time.Until(deadline)):
		saved = false
		select {
		case ok := <-locked:
			safe = safe && ok
		default:
			safe = false
		}
	}
	switch {
	case saved:
		return ""
	case safe:
		return takenAwayLocked
	}
	return takenAwayUnsafe
}
