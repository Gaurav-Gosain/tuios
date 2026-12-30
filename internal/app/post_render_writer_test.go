package app

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func writerToFile(t *testing.T) (*PostRenderWriter, func() string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "prw")
	if err != nil {
		t.Fatalf("temp file: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return NewPostRenderWriter(f), func() string {
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		return string(b)
	}
}

// TestPostRenderWriterKeepsPostRenderDataInsideTheBracket pins that the queued
// graphics land in the same synchronized update as the frame they belong to.
// Outside it they are a second presentation, which is the tearing the bracket
// exists to stop.
func TestPostRenderWriterKeepsPostRenderDataInsideTheBracket(t *testing.T) {
	w, read := writerToFile(t)

	w.QueuePostRender([]byte("QUEUED"))
	if _, err := w.Write([]byte("FRAME")); err != nil {
		t.Fatalf("write: %v", err)
	}

	got := read()
	if !strings.HasPrefix(got, string(frameSyncBegin)) || !strings.HasSuffix(got, string(frameSyncEnd)) {
		t.Fatalf("output is not bracketed: %q", got)
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(got, string(frameSyncBegin)), string(frameSyncEnd))
	if inner != "FRAMEQUEUED" {
		t.Errorf("post-render data is not inside the bracket, after the frame: %q", inner)
	}
}

// TestPostRenderWriterDoesNotNestBrackets covers the frame bubbletea has already
// bracketed, which it does once the host answers the DECRQM query for mode 2026.
// Opening the mode twice and closing it once leaves the host holding a frame it
// was never told to present.
func TestPostRenderWriterDoesNotNestBrackets(t *testing.T) {
	w, read := writerToFile(t)

	frame := "\x1b[?1049h" + string(frameSyncBegin) + "\x1b[5;1Hhello" + string(frameSyncEnd)
	if _, err := w.Write([]byte(frame)); err != nil {
		t.Fatalf("write: %v", err)
	}

	got := read()
	if n := bytes.Count([]byte(got), frameSyncBegin); n != 1 {
		t.Errorf("synchronized update opened %d times, want 1: %q", n, got)
	}
	if n := bytes.Count([]byte(got), frameSyncEnd); n != 1 {
		t.Errorf("synchronized update closed %d times, want 1: %q", n, got)
	}
}

func TestPostRenderWriterReusesOnlySmallFrames(t *testing.T) {
	var out bytes.Buffer
	w := NewPostRenderWriter(&out)
	for _, n := range []int{512, 3, prwBufKeepCap, 1} {
		out.Reset()
		frame := strings.Repeat("x", n)
		w.QueuePostRender([]byte("tail"))
		if _, err := w.Write([]byte(frame)); err != nil {
			t.Fatal(err)
		}
		want := string(frameSyncBegin) + frame + "tail" + string(frameSyncEnd)
		if out.String() != want {
			t.Fatalf("frame of %d bytes has incorrect output", n)
		}
		if cap(w.buf) > prwBufKeepCap || (len(want) <= prwBufKeepCap && cap(w.buf) < len(want)) {
			t.Fatalf("frame of %d bytes kept a buffer of %d bytes", n, cap(w.buf))
		}
	}
}

func TestReuseSynchronizedFrame(t *testing.T) {
	w := NewPostRenderWriter(io.Discard)
	data := []byte("\x1b[?2026h" + strings.Repeat("x", 8192) + "\x1b[?2026l")
	allocs := testing.AllocsPerRun(50, func() {
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("the writer uses %.0f allocations per repeated frame", allocs)
	}
}
