package memtrim

import (
	"os"
	"runtime/debug"
	"time"
)

const (
	startGCPercent = 800
	startHold      = time.Second
)

// HoldForStart lets the heap grow to 32 MB before the first collection, for
// the second in which a client starts and draws its first frame. A collection
// in that time finds little to free and delays the frame. Nothing changes
// when the person set GOGC or GOMEMLIMIT.
func HoldForStart() {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	normal := debug.SetGCPercent(startGCPercent)
	time.AfterFunc(startHold, func() {
		debug.SetGCPercent(normal)
		Request()
	})
}
