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
	onFailure    func(string, []byte)
}

func (f *fileSaver) save(path string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.path, f.data = path, data
	f.asked++
	if f.busy == nil {
		f.busy = make(chan struct{})
		go f.run()
	}
}

func (f *fileSaver) run() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for f.busy != nil {
		path, data, write, failed, n := f.path, f.data, f.write, f.onFailure, f.asked
		f.data = nil
		f.mu.Unlock()
		if write == nil {
			write = func(path string, data []byte) error { return atomicfile.WritePrivate(path, data, true) }
		}
		err := write(path, data)
		if err != nil {
			LogError("Failed to save %s: %v", path, err)
			if failed != nil {
				failed(path, data)
			}
		}
		f.mu.Lock()
		if err == nil {
			f.saved = n
		} else if f.asked == n {
			f.data = data
		}
		close(f.busy)
		f.busy = nil
		if f.asked != n {
			f.busy = make(chan struct{})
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
	if f.busy == nil && f.saved < f.asked {
		f.busy = make(chan struct{})
		go f.run()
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
	files := []*fileSaver{&d.access.file, &d.access.allowed, &d.dispatch.file, &d.conversations.file, &d.outbox.file, &d.agents.deliveries.file}
	files = append(files, extra...)
	for _, f := range files {
		f.retry()
	}
	for _, f := range files {
		if !f.savedBy(deadline) {
			ok = false
		}
	}
	for ok && slices.ContainsFunc(files, (*fileSaver).pending) {
		for _, f := range files {
			ok = ok && f.savedBy(deadline)
		}
	}
	return ok
}

const (
	saveReplyWait   = 2 * time.Second
	takenAwayUnsafe = "The change is in force, but it is not on disk yet. If tuios crashes now, the access can come back."
)

func (d *Daemon) takenAwayWarning(sess *Session) string {
	deadline := time.Now().Add(saveReplyWait)
	state := make(chan bool, 1)
	if sess == nil || !d.goTracked(func() { state <- sess.persistNow() }) {
		state <- sess == nil
	}
	saved := d.access.file.savedBy(deadline) && d.access.allowed.savedBy(deadline)
	select {
	case ok := <-state:
		saved = saved && ok
	case <-time.After(time.Until(deadline)):
		saved = false
	}
	if saved {
		return ""
	}
	return takenAwayUnsafe
}
