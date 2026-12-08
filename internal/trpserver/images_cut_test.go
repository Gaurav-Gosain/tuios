package trpserver

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"testing"
	"time"
)

func cutAll(data []byte, read int) (text []byte, images []string) {
	var c imageCut
	emit := func(b []byte) { text = append(text, b...) }
	img := func(keys string, d []byte) bool {
		images = append(images, fmt.Sprintf("%s:%d:%x", keys, len(d), d[:8]))
		return true
	}
	for off := 0; off < len(data); off += read {
		c.feed(data[off:min(off+read, len(data))], emit, img)
	}
	c.feed(nil, emit, img)
	return text, images
}

func apcStream() []byte {
	img := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("pixels!!"), 4096))
	var s []byte
	s = append(s, "before \x1b_Ga=T,f=100;"...)
	s = append(s, img...)
	s = append(s, "\x1b\\ between \x1b_Ga=t,f=100,m=1;"...)
	s = append(s, img[:4096]...)
	s = append(s, "\x1b\\\x1b_Gm=0;"...)
	s = append(s, img[4096:]...)
	s = append(s, "\x1b\\ a query \x1b_Ga=q;AAAA\x1b\\ an esc \x1b[1m\x1b_ tail"...)
	return s
}

// TestImageCutReadSizes: the cutter must give the same text and the same
// images however the PTY splits the bytes, also when a read ends inside the
// APC start or between the ESC and the backslash of its end.
func TestImageCutReadSizes(t *testing.T) {
	data := apcStream()
	wantText, wantImages := cutAll(data, len(data))
	if len(wantImages) != 2 {
		t.Fatalf("the whole stream in one read cut %d images, want 2: %v", len(wantImages), wantImages)
	}
	for _, read := range []int{1, 2, 3, 5, 7, 64, 4095, 4096} {
		text, images := cutAll(data, read)
		if !bytes.Equal(text, wantText) || fmt.Sprint(images) != fmt.Sprint(wantImages) {
			t.Errorf("reads of %d bytes: text %q images %v, want text %q images %v", read, text, images, wantText, wantImages)
		}
	}
}

func feedUnterminated(size int) {
	data := append([]byte("\x1b_Ga=T,f=100;"), bytes.Repeat([]byte("QUFB"), size/4)...)
	var c imageCut
	for off := 0; off < len(data); off += 4096 {
		c.feed(data[off:min(off+4096, len(data))], func([]byte) {}, func(string, []byte) bool { return true })
	}
}

// TestImageCutCostIsLinear is a perf budget. A program in a pane prints one
// APC that never ends, and the PTY hands it to the server in 4 KiB reads.
// The cutter must take time in proportion to the bytes: the cost per byte
// of 8 MiB may be at most 3 times the cost per byte of 1 MiB. A cutter that
// copies and scans its whole hold on each read costs about 8 times as much
// per byte at 8 MiB, and took 2.9 s for it.
func TestImageCutCostIsLinear(t *testing.T) {
	if testing.Short() {
		t.Skip("timing budget")
	}
	perByte := func(size int) float64 {
		best := time.Duration(1 << 62)
		for range 3 {
			start := time.Now()
			feedUnterminated(size)
			best = min(best, time.Since(start))
		}
		return float64(best) / float64(size)
	}
	small, large := perByte(1<<20), perByte(8<<20)
	t.Logf("cost per byte: %.2f ns at 1 MiB, %.2f ns at 8 MiB", small, large)
	if large > 3*small {
		t.Fatalf("8 MiB of one APC cost %.2f ns per byte, over 3 times the %.2f ns at 1 MiB: the cutter is not linear", large, small)
	}
}

func BenchmarkImageCutUnterminated8MiB(b *testing.B) {
	b.SetBytes(8 << 20)
	for b.Loop() {
		feedUnterminated(8 << 20)
	}
}
