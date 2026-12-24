package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
)

type seenRef struct {
	at   uint64
	hash byte
}

func TestE2EImageRefsArriveAtTheirOffset(t *testing.T) {
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	ring := NewOutputRing(1 << 10)
	_, _ = ring.Write([]byte("ab"))
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{1}})
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{2}})
	_, _ = ring.Write([]byte("cd"))
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{3}})
	var served []byte
	go func() {
		st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: "p"}, nil)
		if err != nil {
			return
		}
		_ = ServePaneOutputRefs(ctx, st, PaneOutputServe{Pane: "p", Ring: ring, Ref: func(r ImageRef) { served = append(served, r.Hash[0]) }})
	}()
	_, st, err := AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	po, err := ReadPaneOutput(st)
	if err != nil {
		t.Fatal(err)
	}
	var refs []seenRef
	po.Ref = func(r ImageRef) {
		if r.Seq != po.Seq {
			t.Errorf("ref %d has seq %d, read at %d", r.Hash[0], r.Seq, po.Seq)
		}
		refs = append(refs, seenRef{po.Seq, r.Hash[0]})
	}
	var got []byte
	buf := make([]byte, 16)
	for len(got) < 4 || len(refs) < 3 {
		n, err := po.Read(buf)
		if err != nil {
			t.Fatalf("read: %v, have %q and %v", err, got, refs)
		}
		got = append(got, buf[:n]...)
		if len(got) == 4 && len(refs) == 2 {
			_, _ = ring.Write([]byte("e"))
		}
	}
	want := []seenRef{{2, 1}, {2, 2}, {4, 3}}
	if string(got[:4]) != "abcd" || len(refs) != 3 || refs[0] != want[0] || refs[1] != want[1] || refs[2] != want[2] {
		t.Fatalf("got %q with refs %v, want abcd with %v", got, refs, want)
	}
	if !bytes.Equal(served, []byte{1, 2, 3}) {
		t.Fatalf("Ref saw %v, want [1 2 3]", served)
	}
}

// TestE2EImageHookNamesTheRef: the Image hook of a served stream decides the
// reference the client reads, so a server can send a newer frame in place of
// one it skips.
func TestE2EImageHookNamesTheRef(t *testing.T) {
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	ring := NewOutputRing(1 << 10)
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{1}})
	_, _ = ring.Write([]byte("a"))
	ring.AddRef(ImageRef{Pane: "p", Hash: []byte{2}})
	_, _ = ring.Write([]byte("b"))
	go func() {
		st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: "p"}, nil)
		if err != nil {
			return
		}
		_ = ServePaneOutputRefs(ctx, st, PaneOutputServe{Pane: "p", Ring: ring, Image: func(r ImageRef) ImageRef {
			if r.Hash[0] == 1 {
				r.Hash = []byte{2}
			}
			return r
		}})
	}()
	_, st, err := AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	po, err := ReadPaneOutput(st)
	if err != nil {
		t.Fatal(err)
	}
	var refs []seenRef
	po.Ref = func(r ImageRef) { refs = append(refs, seenRef{po.Seq, r.Hash[0]}) }
	var got []byte
	buf := make([]byte, 16)
	for len(got) < 2 {
		n, err := po.Read(buf)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		got = append(got, buf[:n]...)
	}
	if want := []seenRef{{0, 2}, {1, 2}}; len(refs) != 2 || refs[0] != want[0] || refs[1] != want[1] {
		t.Fatalf("refs %v, want %v", refs, want)
	}
}

func TestOutputRingDropsRefsWithTheirBytes(t *testing.T) {
	ring := NewOutputRing(8)
	var dropped []byte
	ring.Dropped = func(r ImageRef) { dropped = append(dropped, r.Hash[0]) }
	_, _ = ring.Write([]byte("ab"))
	ring.AddRef(ImageRef{Hash: []byte{1}})
	_, _ = ring.Write([]byte("cdef"))
	ring.AddRef(ImageRef{Hash: []byte{2}})
	_, _ = ring.Write([]byte("gh"))
	if len(dropped) != 0 {
		t.Fatalf("dropped %v with every byte held", dropped)
	}
	_, _ = ring.Write([]byte("ijk"))
	if !bytes.Equal(dropped, []byte{1}) {
		t.Fatalf("dropped %v, want [1]", dropped)
	}
	data, at, refs, _ := ring.readRefs(make([]byte, 0, 16), 0, 0)
	if at != 3 || string(data) != "def" || len(refs) != 0 {
		t.Fatalf("read %q at %d with %d refs, want def at 3", data, at, len(refs))
	}
	data, at, refs, _ = ring.readRefs(make([]byte, 0, 16), 6, 0)
	if at != 6 || string(data) != "ghijk" || len(refs) != 1 || refs[0].Hash[0] != 2 {
		t.Fatalf("read %q at %d with %v, want ghijk at 6 after ref 2", data, at, refs)
	}
	if _, _, refs, _ = ring.readRefs(make([]byte, 0, 16), 6, 1); len(refs) != 0 {
		t.Fatalf("a ref already sent came back: %v", refs)
	}
}

func TestE2EImageGoesWholeOrNotAtAll(t *testing.T) {
	c, s := pair(t, true, linkshim.Profile{})
	ctx := ctx10(t)
	img := bytes.Repeat([]byte("0123456789abcdef"), 40000)
	send := func(data []byte, begin ImageBegin, corrupt bool) {
		st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyGraphics), Transfer: begin.Image}, nil)
		if err != nil {
			t.Error(err)
			return
		}
		if corrupt {
			sum := sha256.Sum256(data)
			begin.Hash, begin.Size = sum[:], uint64(len(data))
			w := frame.NewWriter(st)
			_ = w.WriteFrame(frame.TypeImageBegin, begin.Append(nil))
			bad := append([]byte(nil), data...)
			bad[7] ^= 1
			_ = w.WriteFrame(frame.TypeImageChunk, (&ImageChunk{Image: begin.Image, Data: bad}).Append(nil))
		} else if err := SendImage(st, begin, data); err != nil && begin.Image == 1 {
			t.Error(err)
		}
		if have, err := ReadImageHave(st); err == nil && len(have.Hashes) == 1 {
			sum := sha256.Sum256(data)
			if !bytes.Equal(have.Hashes[0], sum[:]) {
				t.Error("ImageHave names another hash")
			}
		}
		_ = st.Close()
	}
	go send(img, ImageBegin{Image: 1, Format: "png"}, false)
	_, st, err := AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	b, data, err := ReadImage(st, 1<<20)
	if err != nil || !bytes.Equal(data, img) || b.Format != "png" {
		t.Fatalf("ReadImage: %v, %d bytes, format %q", err, len(data), b.Format)
	}
	if err := WriteImageHave(st, b.Hash); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	go send(img[:1000], ImageBegin{Image: 2}, true)
	_, st, err = AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadImage(st, 1<<20); !errors.Is(err, ErrImageHash) {
		t.Fatalf("a changed byte gave %v, want ErrImageHash", err)
	}
	st.Abort(CodeOK)

	go send(img, ImageBegin{Image: 3}, false)
	_, st, err = AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadImage(st, 1000); !errors.Is(err, frame.ErrTooLarge) {
		t.Fatalf("an image over the limit gave %v, want ErrTooLarge", err)
	}
	st.Abort(CodeOK)

	go send(img, ImageBegin{Image: 4}, false)
	_, st, err = AcceptStream(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	refused, asked := errors.New("no memory"), 0
	if _, _, err := ReadImageReserved(st, 1<<20, nil, func(n int) error { asked = n; return refused }); !errors.Is(err, refused) || asked != len(img) {
		t.Fatalf("a refused reserve of %d bytes gave %v, want the error of reserve for %d bytes", asked, err, len(img))
	}
	st.Abort(CodeOK)
}
