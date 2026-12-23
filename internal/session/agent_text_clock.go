package session

import "sync"

const textClockRows = 1 << 16

type textClock struct {
	mu          sync.Mutex
	seen        bool
	hash        uint64
	vtSeq       int64
	vtResizes   int64
	changedAt   int64
	changedTick int64
}

// TextChangedAt returns the unix-nano time this PTY's screen text was last
// seen to change, or 0 when it has never written. It is never later than
// LastOutput.
//
// The cache is keyed on what the emulator has taken in (vtSeq and vtResizes),
// not on the pane's output time. Output is stamped when the PTY read loop sees
// it, and the emulator applies it a moment later, so a key on the output time
// let a read in between hash the old screen, call it checked, and then miss the
// new text for good: a short burst after a demotion never brought the pane back
// to working.
func (p *PTY) TextChangedAt() int64 {
	at, _ := p.textChanged()
	return at
}

func (p *PTY) textChanged() (int64, int64) {
	c := &p.textClock
	c.mu.Lock()
	defer c.mu.Unlock()
	h, seq, resizes := p.screenTextState()
	if c.seen && seq == c.vtSeq && resizes == c.vtResizes {
		return c.changedAt, c.changedTick
	}
	if !c.seen || h != c.hash {
		c.changedAt = p.lastOutput.Load()
		c.changedTick = p.outputTick.Load()
	}
	c.seen, c.hash, c.vtSeq, c.vtResizes = true, h, seq, resizes
	return c.changedAt, c.changedTick
}

func (p *PTY) screenTextState() (hash uint64, seq, resizes int64) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	seq, resizes = p.vtSeq, p.vtResizes
	c := &p.textClock
	if c.seen && seq == c.vtSeq && resizes == c.vtResizes {
		return c.hash, seq, resizes
	}
	if p.terminal == nil {
		return 0, seq, resizes
	}
	const offset64, prime64 = 14695981039346656037, 1099511628211
	h := uint64(offset64)
	for _, line := range p.terminal.TailText(textClockRows) {
		for i := range len(line) {
			h = (h ^ uint64(line[i])) * prime64
		}
		h = (h ^ '\n') * prime64
	}
	return h, seq, resizes
}

func (s *Session) textChangedTick(ptyID string) int64 {
	if pty := s.GetPTY(ptyID); pty != nil {
		_, tick := pty.textChanged()
		return tick
	}
	return 0
}

func (s *Session) textChangedAt(ptyID string) int64 {
	if pty := s.GetPTY(ptyID); pty != nil {
		return pty.TextChangedAt()
	}
	return 0
}
