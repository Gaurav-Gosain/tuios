package app

import "sync"

// The daemon holds a pane that streams graphics while every client that paces
// it is behind (internal/session/graphics_backpressure.go). A client reads its
// socket at once whatever its terminal does, so the socket cannot tell the
// daemon that the terminal is slow. The daemon follows each frame with a
// mark, and the passthrough reports the mark once the frame has gone to the
// host: the write that carried it returned, or nothing of it was left to
// write. A host that reads slowly makes that write slow, the pane is not read
// meanwhile, and the program waits in write(), as it does on the terminal
// itself.
//
// A window is held from the moment a command of its pane adds graphics to
// pendingOutput until the write that carries them to the host returns. A mark
// that comes while the window is held is reported when the hold ends.

// markReport sends the latest mark of one pane to the daemon, in order and off
// the caller's goroutine. The passthrough reports under its lock. Marks only
// grow, so a mark that was not sent yet is covered by the one after it.
type markReport struct {
	mu         sync.Mutex
	want, sent uint64
	running    bool
	send       func(mark uint64)
}

// set records the mark to send and starts the sender when it is idle.
func (r *markReport) set(mark uint64) {
	r.mu.Lock()
	if mark > r.want {
		r.want = mark
	}
	start := !r.running && r.want > r.sent
	if start {
		r.running = true
	}
	r.mu.Unlock()
	if start {
		go r.loop()
	}
}

func (r *markReport) loop() {
	for {
		r.mu.Lock()
		if r.want <= r.sent {
			r.running = false
			r.mu.Unlock()
			return
		}
		mark := r.want
		r.mu.Unlock()
		r.send(mark)
		r.mu.Lock()
		r.sent = mark
		r.mu.Unlock()
	}
}

// newMarkReport returns the report function for SetTakenReporter.
func newMarkReport(send func(mark uint64)) func(mark uint64) {
	r := &markReport{send: send}
	return r.set
}

// SetTakenReporter sets how the passthrough tells the daemon that the host took
// a window's frames up to a mark, or with nil that it does not.
func (kp *KittyPassthrough) SetTakenReporter(windowID string, report func(mark uint64)) {
	if kp == nil {
		return
	}
	kp.mu.Lock()
	defer kp.mu.Unlock()
	delete(kp.hostHeld, windowID)
	delete(kp.heldMark, windowID)
	if report == nil {
		delete(kp.takenReport, windowID)
		return
	}
	if kp.takenReport == nil {
		kp.takenReport = make(map[string]func(uint64))
	}
	kp.takenReport[windowID] = report
}

// FrameMarked takes the daemon's mark that follows a frame of windowID. The
// caller runs it once the emulator has parsed everything before the mark.
func (kp *KittyPassthrough) FrameMarked(windowID string, mark uint64) {
	if kp == nil {
		return
	}
	kp.mu.Lock()
	defer kp.mu.Unlock()
	report := kp.takenReport[windowID]
	if report == nil {
		return
	}
	if _, held := kp.hostHeld[windowID]; held || kp.held[windowID] != nil {
		if kp.heldMark == nil {
			kp.heldMark = make(map[string]uint64)
		}
		kp.heldMark[windowID] = mark
		return
	}
	report(mark)
}

// noteHostHeld records that windowID added graphics to pendingOutput. Callers
// hold kp.mu.
func (kp *KittyPassthrough) noteHostHeld(windowID string) {
	if kp.takenReport[windowID] == nil {
		return
	}
	kp.hostHeldSeq++
	if kp.hostHeld == nil {
		kp.hostHeld = make(map[string]uint64)
	}
	kp.hostHeld[windowID] = kp.hostHeldSeq
}

// releaseHostHeld ends the hold of every window whose graphics, up to taken,
// the host has now taken, and reports the mark each one waited with. A window
// whose guest has a synchronized update open still holds what it added.
// Callers hold kp.mu.
func (kp *KittyPassthrough) releaseHostHeld(taken uint64) {
	for windowID, seq := range kp.hostHeld {
		if seq > taken || kp.held[windowID] != nil {
			continue
		}
		delete(kp.hostHeld, windowID)
		if mark := kp.heldMark[windowID]; mark != 0 {
			delete(kp.heldMark, windowID)
			if report := kp.takenReport[windowID]; report != nil {
				report(mark)
			}
		}
	}
}

// releaseAllHostHeld ends every hold, for a frame that sends no graphics to
// the host: while images are hidden the host takes nothing, and a pane held
// for it would wait for nothing.
func (kp *KittyPassthrough) releaseAllHostHeld() {
	if kp == nil {
		return
	}
	kp.mu.Lock()
	defer kp.mu.Unlock()
	if len(kp.hostHeld) > 0 {
		kp.releaseHostHeld(kp.hostHeldSeq)
	}
}

// writePending writes what flushPendingHeld took to the host, then ends the
// hold of the windows it carried. taken is the hostHeldSeq it saw.
func (kp *KittyPassthrough) writePending(data []byte, taken uint64) {
	kp.WriteToHost(data)
	kp.mu.Lock()
	kp.releaseHostHeld(taken)
	kp.mu.Unlock()
}
