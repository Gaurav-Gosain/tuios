package memtrim

import (
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

const (
	startGCPercent = 800
	startHold      = time.Second
)

var startHeld sync.Once

type startMark struct{ _ *byte }

// HoldForStart lets the heap grow to 32 MB before the first collection, for
// the second in which a client starts and draws its first frame. A collection
// in that time finds little to free and delays the frame. The first
// collection ends the hold too: a client that needs more than 32 MB so early
// has a large live heap, and nine times that heap is no limit. Only the first
// call in a process does anything, so an attach that is tried again does not
// take the raised percent for the normal one. Nothing changes when the person
// set GOGC or GOMEMLIMIT.
func HoldForStart() {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	startHeld.Do(holdForStart)
}

func holdForStart() {
	normal := debug.SetGCPercent(startGCPercent)
	end := sync.OnceFunc(func() {
		debug.SetGCPercent(normal)
		Request()
	})
	runtime.SetFinalizer(&startMark{}, func(*startMark) { end() })
	time.AfterFunc(startHold, end)
}
