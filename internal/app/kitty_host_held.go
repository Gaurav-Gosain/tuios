package app

import "sync"

type markReport struct {
	mu         sync.Mutex
	want, sent uint64
	running    bool
	send       func(mark uint64)
}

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

func (kp *KittyPassthrough) writePending(data []byte, taken uint64) {
	kp.WriteToHost(data)
	kp.mu.Lock()
	kp.releaseHostHeld(taken)
	kp.mu.Unlock()
}
