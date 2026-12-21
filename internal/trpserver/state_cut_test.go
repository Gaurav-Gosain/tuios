package trpserver

import (
	"bytes"
	"testing"

	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
)

// TestStateJumpKeepsAnUnackedImage: a switch to screen state goes back to
// the screen at an image cut the client has not acked, so the output from
// there carries the image ref. A cut while in state does the same.
func TestStateJumpKeepsAnUnackedImage(t *testing.T) {
	ring := session.NewOutputRing(1 << 20)
	v := newPaneView(1, "p", ring)
	v.resize(20, 5)
	v.write([]byte("before"))
	if _, _, on := v.enterState(); !on {
		t.Fatal("no image is cut, but the view did not enter state")
	}
	v.setInState(false)

	ring.AddRef(session.ImageRef{Pane: "p"})
	v.noteImage()
	cut := ring.End()
	v.write([]byte(" after"))
	at, rp, on := v.enterState()
	if on {
		t.Fatal("the view entered state over an unacked image")
	}
	if at != cut || !bytes.Contains(rp, []byte("before")) || bytes.Contains(rp, []byte("after")) {
		t.Fatalf("resume at %d with %q, want %d with the screen at the cut", at, rp, cut)
	}

	v.ack(&msg.PaneStateAck{Output: ring.End()})
	if _, _, on := v.enterState(); !on {
		t.Fatal("the image is acked, but the view did not enter state")
	}
	ring.AddRef(session.ImageRef{Pane: "p"})
	v.noteImage()
	v.write([]byte(" more"))
	v.mu.Lock()
	at, rp = v.cutLocked()
	v.mu.Unlock()
	if rp == nil || at != ring.End()-uint64(len(" more")) {
		t.Fatalf("a cut in state gave %d %q, want a keyframe at the cut", at, rp)
	}

	ring.AddRef(session.ImageRef{Pane: "p", Seq: ring.End()})
	if !ring.DropOldestImage() || !ring.DropOldestImage() {
		t.Fatal("the ring did not drop its images")
	}
	v.write([]byte(" last"))
	ring.AddRef(session.ImageRef{Pane: "p", Seq: ring.End()})
	v.noteImage()
	last := ring.End()
	v.mu.Lock()
	at, rp = v.cutLocked()
	v.mu.Unlock()
	if rp == nil || at != last || !bytes.Contains(rp, []byte("last")) {
		t.Fatalf("after the cut image was dropped, a new image gave %d %q, want a keyframe at %d", at, rp, last)
	}
}
