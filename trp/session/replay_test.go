package session

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"tuios.dev/trp/transport"
)

type replayStream struct {
	transport.Stream
	wire bytes.Buffer
}

func (s *replayStream) Write(p []byte) (int, error) { return s.wire.Write(p) }
func (s *replayStream) Read(p []byte) (int, error)  { return s.wire.Read(p) }

func TestReplayAfterImageEviction(t *testing.T) {
	ring := NewOutputRing(1024)
	_, _ = ring.Write([]byte("\x1b[s"))
	cut := ring.End()
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{1}})
	_, _ = ring.Write([]byte("\x1b[u"))
	last := ring.End()
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{2}})
	_, _ = ring.Write([]byte("\r\n"))
	if !ring.DropOldestImage() {
		t.Fatal("failed to drop the first frame")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var st replayStream
	replay := []byte("\x1bc\x1b[s")
	err := ServePaneOutputReplay(ctx, &st, "p", ring, cut, replay)
	if !errors.Is(err, ErrOutputOverrun) || st.wire.Len() != 0 {
		t.Fatalf("stale replay sent %q and returned %v, want no bytes and ErrOutputOverrun", st.wire.Bytes(), err)
	}
	if err := ServePaneOutputReplay(ctx, &st, "p", ring, last, replay); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	po, err := ReadPaneOutput(&st)
	if err != nil {
		t.Fatal(err)
	}
	if po.Seq != last || !bytes.Equal(po.Replay, replay) {
		t.Fatalf("got replay %q at %d, want %q at %d", po.Replay, po.Seq, replay, last)
	}
	var hash []byte
	po.Ref = func(ref ImageRef) { hash = ref.Hash }
	buf := make([]byte, 16)
	n, err := po.Read(buf)
	if err != nil || string(buf[:n]) != "\r\n" || !bytes.Equal(hash, []byte{2}) {
		t.Fatalf("got image %x and output %q, error %v", hash, buf[:n], err)
	}
}
