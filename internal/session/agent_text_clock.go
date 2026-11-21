package session

import "sync"

// textClockRows is more rows than any screen has, so TailText reads the whole
// visible screen.
const textClockRows = 1 << 16

// textClock records when the text on a pane's screen last changed, for the
// agent-state silence timer.
//
// The timer used to read the pane's output clock, and output is not
// activity. An agent that draws its own blinking cursor (Mistral Vibe does,
// and so does any Textual program) inverts one cell and clears it again twice
// a second while it waits at its prompt. Every blink is output, so a pane the
// detector had called working was never silent and stayed working for as long
// as the agent was open. A blink changes a cell's style and not its text, so
// this clock keeps still through it.
//
// The clock is read lazily: the screen is hashed only when someone asks and
// the pane has written since the last hash, so a pane nobody asks about costs
// nothing and the PTY read loop does no extra work. A change found by a read is
// stamped with the pane's latest output time, the latest moment it can have
// happened, which errs toward working.
//
// A working agent that changes only colours (a shimmer on fixed text, with no
// counter or spinner glyph) reads as silent too. That pane falls to unknown
// after the stall window unless its harness's screen rules say working, which
// is the honest answer for a pane nothing can read.
//
// A resize redraws the screen, and a redraw that moves text changes the hash.
// A quiet TUI agent that repaints on SIGWINCH reads as working for one stall
// window after the pane is resized. That is the same errs-toward-working as
// above, and no worse than before the clock existed.
//
// Lock order: textClock.mu, then PTY.terminalMu, which is a leaf.
type textClock struct {
	mu        sync.Mutex
	seen      bool
	hash      uint64
	vtSeq     int64 // what the emulator had taken in when hash was taken
	vtResizes int64
	changedAt int64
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
	c := &p.textClock
	c.mu.Lock()
	defer c.mu.Unlock()
	h, seq, resizes := p.screenTextState()
	if c.seen && seq == c.vtSeq && resizes == c.vtResizes {
		return c.changedAt
	}
	if !c.seen || h != c.hash {
		// Read after the hash: output that landed while it was taken may be
		// in it, and the stamp must not be earlier than the text it covers.
		c.changedAt = p.lastOutput.Load()
	}
	c.seen, c.hash, c.vtSeq, c.vtResizes = true, h, seq, resizes
	return c.changedAt
}

// screenTextState returns the emulator's position and the hash of the plain
// text of its whole visible screen, styles left out. The hash is zero and
// skipped when the position is the one the clock already hashed, so a pane
// nothing has been written to costs a lock and two loads.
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
	// FNV-1a, inline over the strings, so a rehash allocates nothing.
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

// textChangedAt is TextChangedAt for the PTY ptyID, 0 when there is none. It
// is the clock the silence timer reads.
func (s *Session) textChangedAt(ptyID string) int64 {
	if pty := s.GetPTY(ptyID); pty != nil {
		return pty.TextChangedAt()
	}
	return 0
}
