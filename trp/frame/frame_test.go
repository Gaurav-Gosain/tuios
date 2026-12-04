package frame

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/iotest"
)

// TestVectors pins the byte form of the frame header. A change here breaks
// every SDK, so it is a wire compatibility test.
func TestVectors(t *testing.T) {
	cases := []struct {
		name string
		typ  Type
		body []byte
		want []byte
	}{
		{"empty ping", TypePing, nil, []byte{0x03, 0x00}},
		{"one byte", TypePaneOutput, []byte("a"), []byte{0x21, 0x01, 'a'}},
		{"two byte length", TypePaneOutput, bytes.Repeat([]byte{'x'}, 200), append([]byte{0x21, 0xc8, 0x01}, bytes.Repeat([]byte{'x'}, 200)...)},
		{"two byte type", Type(300), []byte{7}, []byte{0xac, 0x02, 0x01, 0x07}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Append(nil, tc.typ, tc.body)
			if err != nil || !bytes.Equal(got, tc.want) {
				t.Fatalf("Append = % x, %v; want % x", got, err, tc.want)
			}
			if HeaderLen(tc.typ, len(tc.body)) != len(tc.want)-len(tc.body) {
				t.Fatalf("HeaderLen = %d", HeaderLen(tc.typ, len(tc.body)))
			}
			f, rest, err := Parse(tc.want)
			if err != nil || f.Type != tc.typ || !bytes.Equal(f.Body, tc.body) || len(rest) != 0 {
				t.Fatalf("Parse = %v %q %d %v", f.Type, f.Body, len(rest), err)
			}
		})
	}
}

// TestMalformed lists every way a header can be wrong.
func TestMalformed(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want error
	}{
		{"empty", nil, ErrTruncated},
		{"type cut", []byte{0x80}, ErrTruncated},
		{"length missing", []byte{0x03}, ErrTruncated},
		{"body cut", []byte{0x21, 0x02, 'a'}, ErrTruncated},
		{"overlong type", []byte{0x83, 0x00, 0x00}, ErrVarint},
		{"overlong length", []byte{0x03, 0x80, 0x00}, ErrVarint},
		{"type over 64 bits", []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x02, 0x00}, ErrVarint},
		{"too large", []byte{0x21, 0x81, 0x80, 0x40}, ErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := Parse(tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("Parse(% x) = %v, want %v", tc.in, err, tc.want)
			}
			r := NewReader(bytes.NewReader(tc.in))
			_, err := r.Next()
			want := tc.want
			if len(tc.in) == 0 {
				want = io.EOF
			}
			if !errors.Is(err, want) {
				t.Fatalf("Reader.Next = %v, want %v", err, want)
			}
		})
	}
	if _, err := Append(nil, TypePaneOutput, make([]byte, MaxSize+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Append over MaxSize = %v", err)
	}
	if err := NewWriter(io.Discard).WriteFrame(TypePaneOutput, make([]byte, MaxSize+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("WriteFrame over MaxSize = %v", err)
	}
	if !errors.Is(ErrTruncated, io.ErrUnexpectedEOF) {
		t.Fatal("ErrTruncated does not match io.ErrUnexpectedEOF")
	}
}

// TestStream sends frames of every size class through a Writer and reads them
// back one byte per read, so every header and body crosses read boundaries.
func TestStream(t *testing.T) {
	sizes := []int{0, 1, 127, 128, 4095, 4096, 4097, copyLimit, copyLimit + 1, MaxSize}
	var stream bytes.Buffer
	w := NewWriter(&stream)
	for i, n := range sizes {
		if err := w.WriteFrame(Type(i+1), bytes.Repeat([]byte{byte(i)}, n)); err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range []io.Reader{bytes.NewReader(stream.Bytes()), iotest.OneByteReader(bytes.NewReader(stream.Bytes())), iotest.DataErrReader(bytes.NewReader(stream.Bytes()))} {
		r := NewReader(src)
		for i, n := range sizes {
			f, err := r.Next()
			if err != nil {
				t.Fatalf("frame %d: %v", i, err)
			}
			if f.Type != Type(i+1) || len(f.Body) != n || (n > 0 && (f.Body[0] != byte(i) || f.Body[n-1] != byte(i))) {
				t.Fatalf("frame %d: type %v len %d", i, f.Type, len(f.Body))
			}
		}
		if _, err := r.Next(); err != io.EOF {
			t.Fatalf("after last frame: %v, want io.EOF", err)
		}
	}
	r := NewReader(bytes.NewReader(stream.Bytes()))
	r.SetMaxSize(copyLimit)
	for range 8 {
		if _, err := r.Next(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Next(); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("frame over SetMaxSize: %v", err)
	}
	if _, err := r.Next(); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("error is not sticky: %v", err)
	}
}

func TestStreamCutInsideFrame(t *testing.T) {
	b, _ := Append(nil, TypePaneOutput, []byte("hello"))
	r := NewReader(bytes.NewReader(b[:len(b)-1]))
	if _, err := r.Next(); !errors.Is(err, ErrTruncated) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("cut stream: %v", err)
	}
}

type shortWriter struct{}

func (shortWriter) Write(b []byte) (int, error) { return len(b) - 1, nil }

func TestWriterShortWrite(t *testing.T) {
	w := NewWriter(shortWriter{})
	if err := w.WriteFrame(TypePing, nil); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write: %v", err)
	}
	if err := w.WriteFrame(TypePing, nil); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("error is not sticky: %v", err)
	}
}

// TestZeroAlloc is the perf budget: a steady stream reads and writes frames
// with no allocation.
func TestZeroAlloc(t *testing.T) {
	body := bytes.Repeat([]byte{'x'}, 1000)
	var stream bytes.Buffer
	w := NewWriter(&stream)
	_ = w.WriteFrame(TypePaneOutput, body)
	if n := testing.AllocsPerRun(100, func() {
		stream.Reset()
		_ = w.WriteFrame(TypePaneOutput, body)
	}); n != 0 {
		t.Fatalf("WriteFrame allocates %v times", n)
	}
	one := append([]byte(nil), stream.Bytes()...)
	src := bytes.NewReader(one)
	r := NewReader(src)
	_, _ = r.Next()
	if n := testing.AllocsPerRun(100, func() {
		src.Reset(one)
		r.Reset(src)
		if _, err := r.Next(); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatalf("Next allocates %v times", n)
	}
}

func BenchmarkReadFrame(b *testing.B) {
	one, _ := Append(nil, TypeInput, []byte("0123456789"))
	stream := bytes.Repeat(one, 1000)
	src := bytes.NewReader(stream)
	r := NewReader(src)
	b.SetBytes(int64(len(one)))
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i%1000 == 0 {
			src.Reset(stream)
			r.Reset(src)
		}
		if _, err := r.Next(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWriteFrame(b *testing.B) {
	body := []byte("0123456789")
	w := NewWriter(io.Discard)
	b.SetBytes(int64(len(body) + 2))
	b.ReportAllocs()
	for b.Loop() {
		_ = w.WriteFrame(TypeInput, body)
	}
}
