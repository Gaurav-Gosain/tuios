//go:build unix && !js

package session

import (
	"os"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
)

func killPaneTree(proc *os.Process, exited <-chan struct{}) {
	if proc == nil {
		return
	}
	if !ptyspawn.HangUp(proc.Pid) || exited == nil {
		_ = proc.Kill()
		return
	}
	done := startPaneGrace()
	go func() {
		defer endPaneGrace(done)
		grace := time.NewTimer(paneCloseGrace)
		defer grace.Stop()
		select {
		case <-exited:
		case <-grace.C:
			_ = proc.Kill()
			grace.Reset(paneCloseGrace)
			select {
			case <-exited:
			case <-grace.C:
			}
		}
	}()
}

const paneCloseGrace = time.Second

var paneGraces = struct {
	sync.Mutex
	running map[chan struct{}]struct{}
}{running: map[chan struct{}]struct{}{}}

func startPaneGrace() chan struct{} {
	done := make(chan struct{})
	paneGraces.Lock()
	paneGraces.running[done] = struct{}{}
	paneGraces.Unlock()
	return done
}

func endPaneGrace(done chan struct{}) {
	paneGraces.Lock()
	delete(paneGraces.running, done)
	paneGraces.Unlock()
	close(done)
}

func waitPaneGraces() {
	paneGraces.Lock()
	started := make([]chan struct{}, 0, len(paneGraces.running))
	for done := range paneGraces.running {
		started = append(started, done)
	}
	paneGraces.Unlock()
	for _, done := range started {
		<-done
	}
}
