package session

import (
	"testing"

	"tuios.dev/vt"
)

// applyToPane writes text to the pane's emulator the way the VT writer does:
// under terminalMu, with vtSeq moved to the position the text ends at.
func applyToPane(p *PTY, text string) {
	p.terminalMu.Lock()
	defer p.terminalMu.Unlock()
	_, _ = p.terminal.Write([]byte(text))
	p.vtSeq += int64(len(text))
}

// A pane's output is stamped when the read loop sees it, and the emulator
// applies it a moment later. A read of the clock in between must not count as
// having looked at that output: when the text is applied, the clock has to see
// it and stamp it, or a short burst after a demotion never brings the pane
// back to working.
func TestTextClockSeesABurstThatLandsAfterARead(t *testing.T) {
	p := &PTY{terminal: vt.NewEmulator(40, 5)}
	applyToPane(p, "prompt> ")
	p.lastOutput.Store(100)
	if got := p.TextChangedAt(); got != 100 {
		t.Fatalf("first read = %d, want 100", got)
	}

	// The burst is stamped but the emulator has not taken it in yet.
	p.lastOutput.Store(200)
	if got := p.TextChangedAt(); got != 100 {
		t.Fatalf("read before the emulator applied the burst = %d, want 100", got)
	}

	applyToPane(p, "working...")
	if got := p.TextChangedAt(); got != 200 {
		t.Fatalf("read after the burst was applied = %d, want 200", got)
	}
}

// A repaint that changes a cell's style and not its text leaves the clock
// still, and so does a read with nothing new applied.
func TestTextClockIgnoresAStyleOnlyRepaint(t *testing.T) {
	p := &PTY{terminal: vt.NewEmulator(40, 5)}
	applyToPane(p, "prompt> ")
	p.lastOutput.Store(100)
	_ = p.TextChangedAt()

	p.lastOutput.Store(300)
	applyToPane(p, "\x1b[7m\x1b[1;8H \x1b[0m\x1b[1;8H ") // a blink: invert one cell, clear it
	if got := p.TextChangedAt(); got != 100 {
		t.Fatalf("a blink moved the clock to %d, want 100", got)
	}
}
