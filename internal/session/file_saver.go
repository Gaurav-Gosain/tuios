package session

import (
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

type fileSaver struct {
	mu      sync.Mutex
	path    string
	data    []byte
	waiting bool
	busy    chan struct{}
	write   func(path string, data []byte) error
}

func (f *fileSaver) save(path string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.path, f.data, f.waiting = path, data, true
	if f.busy == nil {
		f.busy = make(chan struct{})
		go f.run()
	}
}

func (f *fileSaver) run() {
	for {
		f.mu.Lock()
		if !f.waiting {
			close(f.busy)
			f.busy = nil
			f.mu.Unlock()
			return
		}
		path, data, write := f.path, f.data, f.write
		f.data, f.waiting = nil, false
		f.mu.Unlock()
		if write == nil {
			write = func(path string, data []byte) error { return atomicfile.WritePrivate(path, data, false) }
		}
		if err := write(path, data); err != nil {
			LogError("Failed to save %s: %v", path, err)
		}
	}
}

func (d *Daemon) waitSaves() {
	d.access.file.wait()
	d.dispatch.file.wait()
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
