//go:build linux && !sim

package panescope

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
)

const limitWait = 15 * time.Second

type limited struct {
	kills uint64
	tell  func(uint64)
}

var limits struct {
	mu  sync.Mutex
	set *dirwatch.Set
	of  map[string]*limited
}

func limit(pid int, most uint64, tell func(uint64), logf func(string, ...any)) {
	if _, ok := serviceSlice(); !ok {
		return
	}
	path := ""
	for end := time.Now().Add(limitWait); ; time.Sleep(restStep) {
		if path = cgroupOf(pid); isScopeOf(filepath.Base(path), pid) {
			break
		}
		if path == "" || off.Load() || time.Now().After(end) {
			return
		}
	}
	name := filepath.Base(path)
	if err := managerCall("SetUnitProperties", "sba(sv)", limitBody(name, most)); err != nil {
		logf("The pane %s has no memory limit: %v", name, err)
		return
	}
	if err := watchLimit(filepath.Join(cgroupRoot, path, "memory.events"), tell); err != nil {
		logf("tuios cannot tell when %s reaches its memory limit: %v", name, err)
	}
}

func limitBody(name string, most uint64) []byte {
	e := &enc{}
	e.str(name)
	e.u32(1)
	at, start := e.beginArray(8)
	for key, v := range map[string]uint64{"MemoryMax": most, "MemorySwapMax": most / 4} {
		e.prop(key, "t")
		e.align(8)
		e.b = binary.LittleEndian.AppendUint64(e.b, v)
	}
	e.endArray(at, start)
	return e.b
}

func watchLimit(file string, tell func(uint64)) error {
	limits.mu.Lock()
	defer limits.mu.Unlock()
	if limits.set == nil {
		set, err := dirwatch.NewFileSet(limitReached)
		if err != nil {
			return err
		}
		limits.set, limits.of = set, map[string]*limited{}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	limits.of[file] = &limited{kills: sumOf(string(raw), "oom_kill "), tell: tell}
	return limits.set.Add(file)
}

func limitReached(file string) {
	limits.mu.Lock()
	l := limits.of[file]
	raw, err := os.ReadFile(file)
	if err != nil {
		delete(limits.of, file)
	}
	if l == nil || err != nil {
		limits.mu.Unlock()
		return
	}
	now := sumOf(string(raw), "oom_kill ")
	more := now - l.kills
	l.kills = now
	limits.mu.Unlock()
	if more > 0 {
		l.tell(more)
	}
}
