package session

import (
	"testing"

	"tuios.dev/vt"
)

func TestResizeSendsRedrawBeforeLagFrame(t *testing.T) {
	r := newGateRig(t)
	r.pty.terminalMu.Lock()
	r.pty.terminal = vt.NewWithScrollback(80, 24, 100)
	r.pty.terminalMu.Unlock()
	r.cs.mu.Lock()
	sub := r.cs.ptySubscriptions[r.pty.ID]
	r.cs.mu.Unlock()
	sub.frames.Store(true)
	sub.lagged.Store(true)
	r.pty.broadcast(ptyChunk{width: 80, height: 24}, 0)
	if f := r.next(t); f.typ != MsgPTYResized {
		t.Fatalf("Expected the new size first. Got %v.", f.typ)
	}
	r.pty.appendAndBroadcast([]byte("x"))
	if f := r.next(t); f.typ != MsgPTYOutput || string(f.data) != "x" {
		t.Fatalf("Expected the redraw before the frame. Got %v.", MessageTypeName(f.typ))
	}
	if f := r.next(t); f.typ != MsgPTYFrame {
		t.Fatalf("The client still needs a frame. Got %v.", MessageTypeName(f.typ))
	}
}
