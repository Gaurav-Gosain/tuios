package trpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net"
	"testing"

	"tuios.dev/trp/session"
)

func frameOf(shade byte, alpha byte) []byte {
	img := bytes.Repeat([]byte{shade, shade, shade, alpha}, 64*32)
	return img
}

// TestCoverForSkipsToTheNewestFrame: an animation that places each frame over
// the last one, as chafa does for a GIF, lets a stream that has fallen behind
// send the newest frame in place of each older one. A frame that moves the
// screen, sits elsewhere, or lets the old one show through ends the run.
func TestCoverForSkipsToTheNewestFrame(t *testing.T) {
	const keys = "a=T,f=32,s=64,v=32,c=8,r=2,q=2"
	ring := session.NewOutputRing(1 << 20)
	v := newPaneView(1, "p", ring)
	v.resize(40, 10)
	a := &attachment{}
	var refs []session.ImageRef
	put := func(text string, keys string, img []byte) session.ImageRef {
		a.cutText("p", []byte(text))
		v.write([]byte(text))
		ref := imageRef("p", keys, []byte{byte(len(refs) + 1)})
		a.place("p", ring, ref, v, img)
		ring.AddRef(ref)
		ref.Seq = ring.End()
		refs = append(refs, ref)
		return ref
	}
	put("\x1b[2;3H\x1b[s", keys, frameOf(1, 255))
	put("\x1b[u", keys, frameOf(2, 255))
	put("\x1b[u", keys, frameOf(3, 255))
	put("\r\n\x1b[u", keys, frameOf(4, 255))
	put("\x1b[u", keys, frameOf(5, 255))
	put("\x1b[u", keys, frameOf(6, 0x80))
	put("\x1b[u", "a=T,f=32,s=64,v=32,c=9,r=2,q=2", frameOf(7, 255))
	put("\x1b[5;5H", keys, frameOf(8, 255))
	put("", "a=T,i=4,f=32,s=64,v=32,c=8,r=2,q=2", frameOf(9, 255))

	want := map[int]byte{0: 3, 1: 3, 2: 0, 3: 5, 4: 0, 5: 0, 6: 0, 7: 0, 8: 0}
	for i, ref := range refs {
		got := a.coverFor(ref)
		var g byte
		if got != nil {
			g = got[0]
		}
		if g != want[i] {
			t.Errorf("frame %d: coverFor gave %d, want %d", i+1, g, want[i])
		}
	}
}

// TestBudgetDropsAnotherPanesFrames: the image budget is per attach, so a
// GIF that one pane played must not keep a picture in another pane out.
func TestBudgetDropsAnotherPanesFrames(t *testing.T) {
	a := &attachment{rings: map[string]*session.OutputRing{}}
	a.images.budget = 3 * len(frameOf(0, 255))
	for _, p := range []string{"gif", "pic"} {
		r := session.NewOutputRing(1 << 10)
		r.Dropped = a.images.drop
		a.rings[p] = r
	}
	gif := a.rings["gif"]
	for i := range 3 {
		hash, ok := a.images.add("gif", "a=T,f=32", frameOf(byte(i), 255))
		if !ok {
			t.Fatalf("frame %d does not fit an empty budget", i)
		}
		gif.AddRef(imageRef("gif", "a=T,f=32", hash))
		_, _ = gif.Write([]byte("\x1b[u"))
	}
	pic := frameOf(9, 255)
	_, ok := a.images.add("pic", "a=T,f=32", pic)
	for !ok && a.dropOldestImage() {
		_, ok = a.images.add("pic", "a=T,f=32", pic)
	}
	if !ok {
		t.Fatal("the picture found no room while another pane held old frames")
	}
	if n := a.images.size; n != a.images.budget {
		t.Fatalf("the store holds %d bytes, want the budget %d: one frame out, the picture in", n, a.images.budget)
	}
	if a.images.get(sha(frameOf(0, 255))) != nil || a.images.get(sha(frameOf(1, 255))) == nil {
		t.Fatal("the drop did not take the oldest frame")
	}
}

func sha(b []byte) []byte {
	s := sha256.Sum256(b)
	return s[:]
}

// The stream has taken the reference and the text after it from the ring.
// Make the next frame evict that image before the stream looks up its pixels.
func TestEvictedFrameDoesNotHoldPaneOutput(t *testing.T) {
	const pane, keys, tail = "gif", "a=T,f=32", "\x1b[uGIF-2"
	ring := session.NewOutputRing(1024)
	a := &attachment{cs: &clientSession{}, rings: map[string]*session.OutputRing{pane: ring}}
	ring.Dropped = a.images.drop
	first := frameOf(1, 255)
	a.images.budget = len(first)
	hash, ok := a.addImage(pane, keys, ring, first)
	if !ok {
		t.Fatal("The first frame did not fit.")
	}
	ring.AddRef(imageRef(pane, keys, hash))
	_, _ = ring.Write([]byte(tail))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	lc := &linkConn{ctx: ctx}
	reader, writer := net.Pipe()
	defer reader.Close()
	defer writer.Close()
	serve := session.PaneOutputServe{Pane: pane, Ring: ring, Image: func(ref session.ImageRef) session.ImageRef {
		if _, ok := a.addImage(pane, keys, ring, frameOf(2, 255)); !ok || a.images.get(hash) != nil {
			t.Error("The second frame did not evict the first frame.")
		}
		return a.imageFor(lc, ref)
	}}
	done := make(chan error, 1)
	go func() {
		done <- session.ServePaneOutputRefs(ctx, &pipeStream{Conn: writer}, serve)
		_ = writer.Close()
	}()
	out, err := session.ReadPaneOutput(&pipeStream{Conn: reader})
	if err != nil {
		t.Fatal(err)
	}
	out.Ref = func(ref session.ImageRef) {
		t.Errorf("The client must wait for an evicted image %x before it can show the text.", ref.Hash)
	}
	got := make([]byte, len(tail))
	if _, err := io.ReadFull(out, got); err != nil || string(got) != tail {
		t.Fatalf("Got %q and %v. Want %q.", got, err, tail)
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal(err)
	}
}
