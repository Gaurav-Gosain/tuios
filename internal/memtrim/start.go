package memtrim

import (
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"time"
)

const (
	startGCPercent = 800
	startHeapGoal  = 32 << 20
	startHold      = time.Second
)

var startHeld sync.Once

type startMark struct{ _ *byte }

// HoldForStart raises the GC target for the first frame of a client. A
// collection during startup usually finds little to free. A live upgrade
// can already have collected a large heap while reading the window state.
// In that case the raised percentage can set a much higher goal than the
// 32 MiB minimum. Keep the original setting if that happens.
//
// The first collection or a one-second timeout restores the previous
// percentage. A retry never extends the hold. GOGC and GOMEMLIMIT take
// precedence.
func HoldForStart() {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	startHeld.Do(holdForStart)
}

func holdForStart() {
	normal := debug.SetGCPercent(startGCPercent)
	goal := []metrics.Sample{{Name: "/gc/heap/goal:bytes"}}
	metrics.Read(goal)
	if goal[0].Value.Uint64() > startHeapGoal {
		debug.SetGCPercent(normal)
		return
	}
	end := sync.OnceFunc(func() {
		debug.SetGCPercent(normal)
		Request()
	})
	runtime.SetFinalizer(&startMark{}, func(*startMark) { end() })
	time.AfterFunc(startHold, end)
}
