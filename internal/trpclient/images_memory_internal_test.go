package trpclient

import (
	"context"
	"crypto/sha256"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/session"
)

// TestImageReadsShareOneMemoryLimit: a server opens many graphics streams,
// each with a small deflate image that decodes to the largest size. The client
// holds the decoded images of all streams it reads, so it must read only as
// many at once as ImageMemory allows, and the rest must wait for their turn.
func TestImageReadsShareOneMemoryLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &Client{ctx: ctx, opts: Options{Logf: func(string, ...any) {}}, bridges: map[uint64]*bridge{}}
	const streams, wire, raw = 8, 32 << 20, MaxImage
	const want = ImageMemory / (wire + raw)
	hash := sha256.Sum256(nil)
	var taken atomic.Int64
	var readers, writers sync.WaitGroup
	var pipes []*io.PipeWriter
	for i := range uint64(streams) {
		r, w := io.Pipe()
		pipes = append(pipes, w)
		readers.Go(func() { c.readImage(&pipeStream{r: r}) })
		writers.Go(func() {
			fw := frame.NewWriter(w)
			begin := session.ImageBegin{Image: i, Hash: hash[:], Size: wire, Encoding: "deflate", RawSize: raw}
			if fw.WriteFrame(frame.TypeImageBegin, begin.Append(nil)) != nil {
				return
			}
			chunk := session.ImageChunk{Image: i, Data: make([]byte, 256<<10)}
			if fw.WriteFrame(frame.TypeImageChunk, chunk.Append(nil)) == nil {
				taken.Add(1)
			}
		})
	}
	for deadline := time.Now().Add(5 * time.Second); taken.Load() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the client reads %d images, want %d at once", taken.Load(), want)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if n := taken.Load(); n != want {
		t.Errorf("the client reads %d images at once, which hold %d MiB, want %d", n, n*(wire+raw)>>20, want)
	}
	for _, w := range pipes {
		_ = w.Close()
	}
	writers.Wait()
	readers.Wait()
	if !c.images.reads().TryAcquire(ImageMemory) {
		t.Error("the image reads that ended still hold memory")
	}
}
