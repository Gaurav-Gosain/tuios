package main

import (
	"testing"
	"time"
)

// TestTypingWithoutALinkIsKept: keys typed while the link is down wait for it.
// Keys that are too old or too many are never typed by themselves, and none is
// lost until the person drops it.
func TestTypingWithoutALinkIsKept(t *testing.T) {
	p := &livePane{changed: func() {}}
	p.Send([]byte("ls"))
	p.Send([]byte(" -l"))
	if w, l := p.Unsent(); w != 5 || l != 0 || string(p.held) != "ls -l" {
		t.Fatalf("%d bytes wait and %d are late: %q", w, l, p.held)
	}
	p.heldAt = time.Now().Add(-2 * holdInput)
	p.sendHeld(nil)
	if w, l := p.Unsent(); w != 0 || l != 5 || string(p.late) != "ls -l" {
		t.Fatalf("old keys: %d bytes wait and %d are late: %q", w, l, p.late)
	}
	p.Send([]byte("x"))
	if string(p.late) != "ls -lx" {
		t.Fatalf("keys after late ones changed their order: %q then %q", p.late, p.held)
	}
	p.SendUnsent()
	if string(p.late) != "ls -lx" {
		t.Fatalf("Send now without a link lost %q", p.late)
	}
	p.DropUnsent()
	if w, l := p.Unsent(); w != 0 || l != 0 {
		t.Fatalf("Discard left %d and %d bytes", w, l)
	}
	p.Send(make([]byte, holdInputMax+1))
	if w, l := p.Unsent(); w != 0 || l != holdInputMax+1 {
		t.Fatalf("too many keys: %d bytes wait and %d are late", w, l)
	}
}

// TestDiscardTakesAllTheKeys: a command and then a long paste without a link are
// one text. Discard takes all of it, and nothing goes when the link is back.
func TestDiscardTakesAllTheKeys(t *testing.T) {
	p := &livePane{changed: func() {}}
	p.Send([]byte("rm -r build\r"))
	p.Send(make([]byte, holdInputMax))
	if w, l := p.Unsent(); w != 0 || l != holdInputMax+12 || string(p.late[:11]) != "rm -r build" {
		t.Fatalf("%d bytes go by themselves and %d wait for the person", w, l)
	}
	p.DropUnsent()
	p.sendHeld(nil)
	if w, l := p.Unsent(); w != 0 || l != 0 || len(p.input) != 0 {
		t.Fatalf("Discard left %d and %d bytes, and %d on their way", w, l, len(p.input))
	}
}
