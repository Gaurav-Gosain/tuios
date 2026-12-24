package trplink

import (
	"bytes"
	"runtime"
	"testing"
)

// TestDecodeImageAllocatesItsSize: the client reserves raw_size bytes for a
// decoded image, so the decoder must not allocate a buffer of twice that.
func TestDecodeImageAllocatesItsSize(t *testing.T) {
	const size = 16 << 20
	raw := bytes.Repeat([]byte("tuios"), size/5+1)[:size]
	wire := CompressImage(raw)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got, err := DecodeImage("deflate", wire, size)
	runtime.ReadMemStats(&after)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("DecodeImage: %v, %d bytes, want %d", err, len(got), size)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > size+size/4 {
		t.Errorf("DecodeImage allocated %d bytes for an image of %d", n, size)
	}
	for _, n := range []int{size - 1, size + 1} {
		if _, err := DecodeImage("deflate", wire, n); err == nil {
			t.Errorf("DecodeImage took an image of %d bytes as one of %d", size, n)
		}
	}
}
