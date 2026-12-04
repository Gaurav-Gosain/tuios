package frame

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/iotest"
)

func seeds(f *testing.F) {
	for _, s := range [][]byte{
		nil, {0x03, 0x00}, {0x21, 0x01, 'a'}, {0xac, 0x02, 0x01, 0x07},
		{0x80}, {0x83, 0x00, 0x00}, {0x21, 0x81, 0x80, 0x40}, {0x03, 0x00, 0x21, 0x02, 'h', 'i'},
	} {
		f.Add(s)
	}
}

// FuzzParse checks that Parse never panics, never reads past its input, and
// that every frame it accepts encodes back to the same bytes.
func FuzzParse(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, in []byte) {
		b := in
		for len(b) > 0 {
			fr, rest, err := Parse(b)
			if err != nil {
				if !errors.Is(err, ErrTruncated) && !errors.Is(err, ErrVarint) && !errors.Is(err, ErrTooLarge) {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			if len(fr.Body) > MaxSize || len(rest) >= len(b) {
				t.Fatalf("bad split: body %d rest %d of %d", len(fr.Body), len(rest), len(b))
			}
			again, err := Append(nil, fr.Type, fr.Body)
			if err != nil || !bytes.Equal(again, b[:len(b)-len(rest)]) {
				t.Fatalf("re-encode differs: % x vs % x", again, b[:len(b)-len(rest)])
			}
			b = rest
		}
	})
}

// FuzzReader checks that a Reader reading one byte at a time returns the same
// frames and the same final error as Parse on the whole input.
func FuzzReader(f *testing.F) {
	seeds(f)
	f.Fuzz(func(t *testing.T, in []byte) {
		r := NewReader(iotest.OneByteReader(bytes.NewReader(in)))
		b := in
		for {
			want, rest, perr := Parse(b)
			got, rerr := r.Next()
			if perr != nil {
				if len(b) == 0 {
					perr = io.EOF
				}
				if !errors.Is(rerr, perr) {
					t.Fatalf("Reader error %v, Parse error %v", rerr, perr)
				}
				return
			}
			if rerr != nil || got.Type != want.Type || !bytes.Equal(got.Body, want.Body) {
				t.Fatalf("Reader %v %q %v, Parse %v %q", got.Type, got.Body, rerr, want.Type, want.Body)
			}
			b = rest
		}
	})
}

// FuzzRoundTrip checks that any type and body up to the fuzz input size
// survive a Writer and a Reader.
func FuzzRoundTrip(f *testing.F) {
	f.Add(uint64(3), []byte(nil))
	f.Add(uint64(1)<<63, []byte("body"))
	f.Fuzz(func(t *testing.T, typ uint64, body []byte) {
		var buf bytes.Buffer
		if err := NewWriter(&buf).WriteFrame(Type(typ), body); err != nil {
			t.Fatal(err)
		}
		if buf.Len() != HeaderLen(Type(typ), len(body))+len(body) {
			t.Fatalf("length %d", buf.Len())
		}
		fr, err := NewReader(&buf).Next()
		if err != nil || fr.Type != Type(typ) || !bytes.Equal(fr.Body, body) {
			t.Fatalf("got %v %q %v", fr.Type, fr.Body, err)
		}
	})
}
