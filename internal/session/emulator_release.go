package session

import "time"

type altScreenReleaser interface {
	ReleaseAltScreen()
}

type reflowScratchReleaser interface {
	ReleaseReflowScratch()
}

const idleRingReleaseAfter = 10 * time.Second

func (p *PTY) releaseIdleRing(now time.Time, after time.Duration) bool {
	p.outputMu.Lock()
	hasRing := p.output != nil
	p.outputMu.Unlock()
	if !hasRing {
		return false
	}
	if p.unbroadcast.Load() != 0 {
		return true
	}
	if last := p.LastOutput(); last > 0 && now.UnixNano()-last < int64(after) {
		return true
	}
	p.subscribersMu.RLock()
	busy := false
	for _, sub := range p.subscribers {
		if sub.gapped.Load() || sub.queued.Load() > 0 || sub.gfxHold.Load() {
			busy = true
			break
		}
	}
	p.subscribersMu.RUnlock()
	if busy {
		return true
	}
	p.outputMu.Lock()
	if p.output != nil && p.unbroadcast.Load() == 0 {
		p.output = nil
		hasRing = false
	}
	p.outputMu.Unlock()
	return hasRing
}

func (d *Daemon) releaseEmulatorBuffers() bool {
	now := time.Now()
	after := min(idleRingReleaseAfter, d.cleanupEvery)
	pending := false
	for _, sess := range d.manager.AllSessions() {
		for _, id := range sess.ListPTYIDs() {
			p := sess.GetPTY(id)
			if p == nil {
				continue
			}
			p.terminalMu.Lock()
			if r, ok := p.terminal.(altScreenReleaser); ok {
				r.ReleaseAltScreen()
			}
			if r, ok := p.terminal.(reflowScratchReleaser); ok {
				r.ReleaseReflowScratch()
			}
			p.terminalMu.Unlock()
			if p.releaseIdleRing(now, after) {
				pending = true
			}
		}
	}
	return pending
}
