package session

import (
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
)

// Resizes of the real PTY are coalesced. Every write of a new window size is a
// SIGWINCH for the guest, and a pane gets bursts of them: each attached client
// announces the layout it drew, so a new pane is resized several times in its
// first milliseconds, and a border drag resizes it on every mouse motion.
//
// Most guests only repaint more often than they need to. macOS /bin/bash (bash
// 3.2) dies: its SIGWINCH handler calls malloc, and a signal that lands while
// the shell is already inside malloc, which it is while readline sets LINES and
// COLUMNS at startup, deadlocks it on its own allocator lock. libplatform
// aborts it and the kernel kills it a few milliseconds after the pane opened.
//
// The rule is leading edge and trailing edge. A size change after a quiet
// period reaches the kernel at once, so the first correct size is never
// delayed. A change inside the quiet period is held, later ones replace it,
// and the last is written when the period ends. The pane's recorded size, its
// emulator and every subscriber still change at once (see PTY.Resize); only the
// guest hears about a burst later, and only once.
const (
	// winsizeQuiet is the least time between two window size writes. It is
	// about two frames: a drag still resizes the guest smoothly, and a burst
	// of announcements from several clients becomes one write.
	winsizeQuiet = 30 * time.Millisecond

	// winsizeStartup is how long after the spawn a held size waits for. A
	// shell is most fragile while it starts, and bash 3.2 was measured dying
	// 60 to 100 ms after launch on a loaded machine, so every size after the
	// first is held until the shell has had time to reach its prompt.
	winsizeStartup = 250 * time.Millisecond
)

// setWinsizeLocked asks for the real PTY to be width by height cells. It writes now
// or holds the size for later, by the rule above. The caller holds winsizeMu.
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

// winsizeDue is when the next window size write may happen. The first write
// of a pane's life is due at once. The caller holds winsizeMu.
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

// writeWinsizeLocked writes the size to the kernel now, with the pixel size
// from the last cell size a client reported, and drops any held size. The
// caller holds winsizeMu.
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
	// Cleared once the kernel has the size, not before. flushWinsize reads the
	// flag without the lock, and a clear ahead of the ioctl let a keystroke
	// through to a guest that then read the size from before the burst.
	p.winsizeHeld.Store(false)
	return err
}

// A pane's shell can put back the window size the daemon has just replaced.
// GNU readline, which bash reads its command lines with, reads the window
// size and writes the same value straight back each time it starts reading a
// line (set_winsize in rltty.c, called from rl_prep_terminal; the write is
// there to stop a shell in the background with SIGTTOU). The read and the
// write are two ioctls, not one step: a resize the daemon writes between them
// is undone by the write, the kernel is back at the old size, and the
// daemon's record still says the new one, so nothing writes it again. The
// pane's programs, `stty size` among them, see the old size until the next
// resize. macOS /bin/bash (bash 3.2, readline 5.2) was caught doing it under
// load, to a resize that landed as the shell went back to its prompt (issue
// #1827); readline 8.2 has the same code.
//
// tuios cannot make readline's two calls one, but it can see what they leave:
// readline draws its prompt after the write, so the reader takes that output
// after the kernel has the old size. After each chunk of output the reader
// compares the kernel's size with the size the daemon's last write replaced,
// and when the kernel holds that size again, writes the daemon's size again.
// Input does the same check first (flushWinsize), for a command typed before
// the reader got to the prompt.
//
// Only that size is undone: a program in the pane that sets a size of its
// own, or a pixel size of its own (e2e/tui/cellsize), is not fought. Only the
// last replaced size is known: a shell held between its two calls across two
// writes, at least the quiet period apart, puts back a size that is not
// caught. Cells only: a write that changes the pixels alone has no cell size
// to be put back.
//
// The check is armed by a write that changes the cells, and costs the lock
// and a TIOCGWINSZ on each chunk of output and each input while it is. The
// first check at least winsizeKeepFor after that write that does not find
// the replaced size disarms it, and output and input go back to one atomic
// load. A put-back later than that is not caught.

// winsizeKeepFor is how long after the write that armed it a check keeps
// looking for the replaced size. The shell's read comes before the write and
// its put-back straight after its read (125 us apart in the #1827 log), so
// the put-back follows the write closely; a second leaves room for a shell
// held between its two calls on a loaded machine.
const winsizeKeepFor = time.Second

// winsizeKeep is what it takes to find a replaced window size put back.
// armed is read without the lock on each chunk of output and each input; the
// rest is guarded by the lock that serializes the pane's window size writes.
type winsizeKeep struct {
	// armed is set by a write that changes the cells, and cleared by the
	// first check at least winsizeKeepFor after it that finds no put-back.
	armed atomic.Bool
	// armedAt is when the write that last set armed happened.
	armedAt time.Time
	// wroteW and wroteH are the cells of the last write, replacedW and
	// replacedH the cells the kernel had before the last write that changed
	// them.
	wroteW, wroteH       int
	replacedW, replacedH int
}

// wrote records a successful write at now of w by h cells over oldW by oldH,
// which readOld says were read.
func (k *winsizeKeep) wrote(oldW, oldH int, readOld bool, w, h int, now time.Time) {
	k.wroteW, k.wroteH = w, h
	if readOld && (oldW != w || oldH != h) {
		k.replacedW, k.replacedH = oldW, oldH
		k.armedAt = now
		k.armed.Store(true)
	}
}

// check reports whether a kernel size of w by h cells, read at now, is the
// replaced size put back over the last write. Any other size read at least
// winsizeKeepFor after the write that armed the keep disarms it.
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

// kernelCells reads the pty's window size in cells from the kernel. ok is
// false for a pane with no size of its own to read, such as a remote pane.
func kernelCells(p any) (w, h int, ok bool) {
	s, isSizer := p.(interface{ Size() (int, int, error) })
	if !isSizer {
		return 0, 0, false
	}
	w, h, err := s.Size()
	return w, h, err == nil
}

// keepWinsize writes the pane's window size again when the kernel holds the
// size the last write replaced. The reader calls it after each chunk of
// output; see winsizeKeep. The write goes through setWinsizeLocked, so it
// keeps the quiet period between two writes a starting bash 3.2 needs.
func (p *PTY) keepWinsize() {
	if !p.winsizeKeep.armed.Load() || p.frozen.Load() {
		return
	}
	p.winsizeMu.Lock()
	defer p.winsizeMu.Unlock()
	// A held size is about to be written over whatever the kernel has.
	if p.winsizeClosed || p.winsizeHeld.Load() {
		return
	}
	p.rewritePutBackLocked(false)
}

// rewritePutBackLocked writes the last size again if the kernel holds the
// size it replaced: at once when now is set, else by the burst rule. The
// caller holds winsizeMu.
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

// flushWinsize writes a held size now, if there is one, and otherwise writes
// the last size again if the guest put back the one it replaced. Write calls
// it before input, so a guest that reads its size after a resize and a
// keystroke reads the size the resize set: `stty size` typed straight after a
// resize answers with the new size, not the one before the burst, nor the one
// a shell put back before the reader saw its prompt (see winsizeKeep).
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

// winsizeTimerFired writes a held size once it is due. A timer that was
// stopped too late to keep it from firing finds nothing held, or a size held
// since that is not due yet and has a timer of its own.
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

// writeHeldWinsizeLocked writes the held size. The caller holds winsizeMu.
func (p *PTY) writeHeldWinsizeLocked() {
	if err := p.writeWinsizeLocked(p.heldWidth, p.heldHeight, time.Now()); err != nil {
		debugLog("[DEBUG] PTY %s: held resize to %dx%d failed: %v", shortID(p.ID), p.heldWidth, p.heldHeight, err)
	}
}

// closeWinsize stops any held size from being written. Close calls it before
// the pty is closed, so a timer that fires late cannot write to a descriptor
// the process may already have reused.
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

// checkWinsizeLocked reads the size back after a write and writes it once more
// when the kernel does not hold it.
//
// On macOS a write was seen lost under load: TIOCSWINSZ on the right master
// returned no error, a TIOCGWINSZ right after read the size from before, and
// the pane's programs saw that size until the next change. The daemon's own
// record said the new size, so nothing would ever write it again: the pane
// stayed at a size nobody chose. Every window size write in the daemon goes
// through here, and no other writer showed in the daemon or on the tty; what
// puts the old size back is not known. The readback is through the pty's
// Size, never its Fd, which would switch the master to blocking reads. The
// write is tried again once, never in a loop, so a program in the pane that
// sets its own size on purpose is not fought. The caller holds winsizeMu.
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
