package session

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func reuseStream() []byte {
	var b bytes.Buffer
	for i := range 400 {
		fmt.Fprintf(&b, "\x1b[3%d;1mline %d\x1b[0m \x1b]0;title %d\x07\x1b[2Kmore \x1b[%d;%dH\xe4\xb8\xad\xf0\x9f\x98\x80\r\n", i%8, i, i, i%20+1, i%60+1)
	}
	return b.Bytes()
}

// The daemon hands the emulator a read buffer it reuses as soon as Write
// returns. The emulator must keep nothing that points into it: a screen fed
// through one buffer that is overwritten after every write must match one fed
// fresh copies, at every split of the stream.
func TestEmulatorKeepsNoInputBytes(t *testing.T) {
	stream := reuseStream()
	for _, size := range []int{1, 3, 7, 64, 1000} {
		want := vt.NewWithScrollback(80, 24, 1000)
		got := vt.NewWithScrollback(80, 24, 1000)
		buf := make([]byte, size)
		for off := 0; off < len(stream); off += size {
			part := stream[off:min(off+size, len(stream))]
			_, _ = want.Write(bytes.Clone(part))
			n := copy(buf, part)
			_, _ = got.Write(buf[:n])
			for i := range buf {
				buf[i] = 0x1b
			}
		}
		ws, _ := snapshot.CapturePacked(want, 80, 24, -1, 0)
		gs, _ := snapshot.CapturePacked(got, 80, 24, -1, 0)
		if !reflect.DeepEqual(ws, gs) {
			t.Fatalf("chunks of %d: a reused buffer changed the screen", size)
		}
	}
}

// With no subscriber, or only ones that take frames, nothing but the
// emulator holds a read, so its buffer goes back for the next read.
func TestQuietPaneReadsAreNotHeld(t *testing.T) {
	p := benchPTY(0)
	if p.readsHeld() {
		t.Fatal("a pane with no subscribers holds its reads")
	}
	p.subscribersMu.Lock()
	sub := newSubscriber()
	p.subscribers["c"] = sub
	p.subscribersMu.Unlock()
	if !p.readsHeld() {
		t.Fatal("a live subscriber does not hold reads")
	}
	if held, _ := p.broadcast(ptyChunk{data: []byte("x")}, 1); !held {
		t.Fatal("a broadcast to a live subscriber was not held")
	}
	sub.gapped.Store(true)
	if p.readsHeld() {
		t.Fatal("a subscriber that takes frames holds reads")
	}
	if held, _ := p.broadcast(ptyChunk{data: []byte("y")}, 2); held {
		t.Fatal("a broadcast to a subscriber that takes frames was held")
	}
}
