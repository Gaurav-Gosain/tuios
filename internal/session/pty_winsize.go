package session

import (
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
)

const (
	winsizeQuiet = 30 * time.Millisecond

	winsizeStartup = 250 * time.Millisecond
)

func (p *PTY) setWinsizeLocked(width, height int) error {
	if p.pty == nil || p.winsizeClosed {
		return nil
	}
	now := time.Now()
	due := p.winsizeDue(now)
	if !now.Before(due) {
		return p.writeWinsizeLocked(width, height, now)
	}
	p.winsizeHeld.Store(true)
	p.heldWidth, p.heldHeight = width, height
	if p.winsizeTimer == nil {
		p.winsizeTimer = time.AfterFunc(due.Sub(now), p.winsizeTimerFired)
	}
	return nil
}

func (p *PTY) winsizeDue(now time.Time) time.Time {
	if p.winsizeWritten.IsZero() {
		return now
	}
	due := p.winsizeWritten.Add(winsizeQuiet)
	if startup := p.spawnedAt.Add(winsizeStartup); !p.spawnedAt.IsZero() && startup.After(due) {
		due = startup
	}
	return due
}

func (p *PTY) writeWinsizeLocked(width, height int, now time.Time) error {
	if p.winsizeTimer != nil {
		p.winsizeTimer.Stop()
		p.winsizeTimer = nil
	}
	p.winsizeWritten = now
	oldW, oldH, readOld := kernelCells(p.pty)
	err := ptyspawn.SetWinsize(p.pty, width, height, width*p.cellWidth, height*p.cellHeight)
	if err == nil {
		p.checkWinsizeLocked(width, height)
		p.winsizeKeep.wrote(oldW, oldH, readOld, width, height, now)
	}
	p.winsizeHeld.Store(false)
	return err
}

const winsizeKeepFor = time.Second

type winsizeKeep struct {
	armed                atomic.Bool
	armedAt              time.Time
	wroteW, wroteH       int
	replacedW, replacedH int
}

func (k *winsizeKeep) wrote(oldW, oldH int, readOld bool, w, h int, now time.Time) {
	k.wroteW, k.wroteH = w, h
	if readOld && (oldW != w || oldH != h) {
		k.replacedW, k.replacedH = oldW, oldH
		k.armedAt = now
		k.armed.Store(true)
	}
}

func (k *winsizeKeep) check(w, h int, now time.Time) (putBack bool) {
	if !k.armed.Load() {
		return false
	}
	if w == k.replacedW && h == k.replacedH && (w != k.wroteW || h != k.wroteH) {
		return true
	}
	if now.Sub(k.armedAt) >= winsizeKeepFor {
		k.armed.Store(false)
	}
	return false
}

func kernelCells(p any) (w, h int, ok bool) {
	s, isSizer := p.(interface{ Size() (int, int, error) })
	if !isSizer {
		return 0, 0, false
	}
	w, h, err := s.Size()
	return w, h, err == nil
}

func (p *PTY) keepWinsize() {
	if !p.winsizeKeep.armed.Load() || p.frozen.Load() {
		return
	}
	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	if p.winsizeClosed || p.winsizeHeld.Load() {
		return
	}
	p.rewritePutBackLocked(false)
}

func (p *PTY) rewritePutBackLocked(now bool) {
	w, h, ok := kernelCells(p.pty)
	if !ok || !p.winsizeKeep.check(w, h, time.Now()) {
		return
	}
	k := &p.winsizeKeep
	LogBasic("PTY %s: the pane put its window size back to %dx%d over %dx%d; written again", shortID(p.ID), w, h, k.wroteW, k.wroteH)
	var err error
	if now {
		err = p.writeWinsizeLocked(k.wroteW, k.wroteH, time.Now())
	} else {
		err = p.setWinsizeLocked(k.wroteW, k.wroteH)
	}
	if err != nil {
		debugLog("[DEBUG] PTY %s: writing the window size %dx%d again failed: %v", shortID(p.ID), k.wroteW, k.wroteH, err)
	}
}

func (p *PTY) flushWinsize() {
	if !p.winsizeHeld.Load() && !p.winsizeKeep.armed.Load() {
		return
	}
	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	if p.winsizeClosed {
		return
	}
	if p.winsizeHeld.Load() {
		p.writeHeldWinsizeLocked()
		return
	}
	if !p.frozen.Load() {
		p.rewritePutBackLocked(true)
	}
}

func (p *PTY) winsizeTimerFired() {
	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	if !p.winsizeHeld.Load() || p.winsizeClosed {
		return
	}
	now := time.Now()
	if now.Before(p.winsizeDue(now)) {
		return
	}
	p.writeHeldWinsizeLocked()
}

func (p *PTY) writeHeldWinsizeLocked() {
	if err := p.writeWinsizeLocked(p.heldWidth, p.heldHeight, time.Now()); err != nil {
		debugLog("[DEBUG] PTY %s: held resize to %dx%d failed: %v", shortID(p.ID), p.heldWidth, p.heldHeight, err)
	}
}

func (p *PTY) closeWinsize() {
	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	p.winsizeClosed = true
	p.winsizeHeld.Store(false)
	if p.winsizeTimer != nil {
		p.winsizeTimer.Stop()
		p.winsizeTimer = nil
	}
}

func (p *PTY) checkWinsizeLocked(width, height int) {
	s, ok := p.pty.(interface{ Size() (int, int, error) })
	if !ok {
		return
	}
	w, h, err := s.Size()
	if err != nil || w == width && h == height {
		return
	}
	err = ptyspawn.SetWinsize(p.pty, width, height, width*p.cellWidth, height*p.cellHeight)
	LogBasic("PTY %s: the window size %dx%d did not hold, the pty had %dx%d; written again (err %v)", shortID(p.ID), width, height, w, h, err)
}
