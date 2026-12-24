package vt

import (
	"bytes"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestScrollbackLZ4RoundTrip(t *testing.T) {
	var logBuf bytes.Buffer
	for i := range 256 {
		fmt.Fprintf(&logBuf, "line %05d: the quick brown fox jumps over the lazy dog 0123456789 abcdef\n", i)
	}
	cases := [][]byte{
		bytes.Repeat([]byte("a"), 20000),
		bytes.Repeat([]byte("abcdef"), 3000),
		logBuf.Bytes(),
		append(bytes.Repeat([]byte("x"), 300), bytes.Repeat([]byte("y"), 300)...),
	}
	rng := rand.New(rand.NewSource(42))
	semi := make([]byte, 32768)
	for i := 0; i < len(semi); {
		if rng.Intn(3) == 0 && i > 64 {
			off := 1 + rng.Intn(min(i, 4096))
			n := min(4+rng.Intn(40), len(semi)-i)
			for j := range n {
				semi[i+j] = semi[i-off+j]
			}
			i += n
		} else {
			semi[i] = byte(rng.Intn(256))
			i++
		}
	}
	cases = append(cases, semi)
	for idx, src := range cases {
		comp := lz4Compress(src)
		if comp == nil {
			t.Fatalf("case %d: expected compressible input (%d bytes)", idx, len(src))
		}
		got := lz4Decompress(nil, comp, len(src))
		if !bytes.Equal(got, src) {
			t.Fatalf("case %d: mismatch (len got %d, want %d)", idx, len(got), len(src))
		}
	}
	incomp := make([]byte, 4096)
	rng.Read(incomp)
	if comp := lz4Compress(incomp); comp != nil {
		got := lz4Decompress(nil, comp, len(incomp))
		if !bytes.Equal(got, incomp) {
			t.Fatalf("random input mismatch")
		}
	}
}

func TestScrollbackCompressedChunksRoundTrip(t *testing.T) {
	sb := NewScrollback(3000)
	makeLine := func(i int) uv.Line {
		s := fmt.Sprintf("row %06d: building package internal/session/scrollback_chunk_%03d ok", i, i%97)
		line := make(uv.Line, 80)
		for x := range line {
			line[x] = uv.EmptyCell
		}
		for x, r := range s {
			line[x] = uv.Cell{Content: string(r), Width: 1}
		}
		return line
	}
	for i := range 3500 {
		sb.PushLine(makeLine(i))
	}
	if sb.Len() != 3000 {
		t.Fatalf("len %d, want 3000", sb.Len())
	}
	compressed := 0
	for i := range sb.chunks {
		if sb.chunks[i].compressed {
			compressed++
		}
	}
	if compressed == 0 {
		t.Fatalf("expected cold chunks to be compressed")
	}
	for _, idx := range []int{0, 1, 255, 256, 1023, 1024, 2999} {
		want := makeLine(500 + idx).String()
		if got := sb.Line(idx).String(); got != want {
			t.Fatalf("Line(%d) = %q, want %q", idx, got, want)
		}
	}
	cp := sb.copyLines(100, 1400)
	if cp.Len() != 1300 {
		t.Fatalf("copy len %d, want 1300", cp.Len())
	}
	cp.Rows(0, 1300, func(i int, line uv.Line) bool {
		want := makeLine(600 + i).String()
		if got := line.String(); got != want {
			t.Fatalf("copy row %d = %q, want %q", i, got, want)
		}
		return true
	})
	sb.SetMaxLines(1200)
	if sb.Len() != 1200 {
		t.Fatalf("after SetMaxLines len %d, want 1200", sb.Len())
	}
	if got, want := sb.Line(0).String(), makeLine(2300).String(); got != want {
		t.Fatalf("after SetMaxLines Line(0) = %q, want %q", got, want)
	}
	sb.truncate(300)
	if sb.Len() != 300 {
		t.Fatalf("after truncate len %d, want 300", sb.Len())
	}
	if got, want := sb.Line(299).String(), makeLine(2599).String(); got != want {
		t.Fatalf("after truncate Line(299) = %q, want %q", got, want)
	}
}

func TestScrollbackTrimCallbackReadsNewHead(t *testing.T) {
	sb := NewScrollback(2)
	for _, s := range []string{"a", "b"} {
		sb.PushLine(uv.Line{{Content: s, Width: 1}})
	}
	if sb.Line(0)[0].Content != "a" {
		t.Fatal("the first line is missing")
	}
	var heads string
	sb.SetOnTrim(func(int) { heads += sb.Line(0)[0].Content })
	sb.PushLine(uv.Line{{Content: "c", Width: 1}})
	sb.SetMaxLines(1)
	if heads != "bc" {
		t.Fatalf("the trim callbacks saw %q, want bc", heads)
	}
}

func TestScrollbackCopySurvivesChunkReuse(t *testing.T) {
	sb := NewScrollback(2000)
	line := styledLine(32)
	line[14] = uv.Cell{Content: SixelMarker(17, 2, 3), Width: 1}
	for i := range 2300 {
		line[0].Content = string(rune('a' + i%26))
		sb.pushFlagged(line, len(line), rowWrapped|rowPadded)
	}
	if !sb.chunks[0].compressed {
		t.Fatal("the oldest chunk did not compress")
	}
	held := sb.Line(0)
	cp := sb.copyLines(7, 1911)
	done := make(chan struct{})
	go func() {
		defer close(done)
		sb.truncate(127)
		for range 4000 {
			sb.PushLine(uv.Line{{Content: "replacement", Width: 1}})
		}
		sb.Clear()
	}()
	seen := 0
	cp.Rows(0, cp.Len(), func(i int, got uv.Line) bool {
		line[0].Content = string(rune('a' + (307+i)%26))
		if !reflect.DeepEqual(got, line) || !cp.Wrapped(i) || !cp.Padded(i) {
			t.Fatalf("the copy changed at row %d", i)
		}
		seen++
		return true
	})
	<-done
	if seen != 1904 || sb.decompBuf != nil {
		t.Fatalf("read %d rows, retained %d decoded bytes", seen, cap(sb.decompBuf))
	}
	line[0].Content = string(rune('a' + 300%26))
	if !reflect.DeepEqual(held, line) {
		t.Fatal("the original decoded line changed")
	}
	cp.Text(0, cp.Len(), func(i, width int, cells []TextCell) bool {
		if width != 32 || len(cells) < 15 || string(cells[14].Content) != line[14].Content {
			t.Fatalf("the image marker changed at row %d", i)
		}
		return true
	})
}
