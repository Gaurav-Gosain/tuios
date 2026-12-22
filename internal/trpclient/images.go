package trpclient

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"sync"

	"golang.org/x/sync/semaphore"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// ImageCache is how many bytes of images a client keeps and tells the server
// it holds. The server sends an image the client holds by reference only.
const ImageCache = 256 << 20

// MaxImage is the largest image a client takes from a server.
const MaxImage = 64 << 20

// ImageMemory is how many bytes the images a client reads at one time hold
// together, before and after they are decoded. An image that needs more than
// is free waits until other reads end. It takes the largest image.
const ImageMemory = 192 << 20

type imageInsert struct {
	at   uint64
	hash string
	keys string
}

type cachedImage struct {
	data []byte
	kept bool
}

type imageCache struct {
	mu   sync.Mutex
	m    map[string]*cachedImage
	size int

	once    sync.Once
	reading *semaphore.Weighted
}

func (ic *imageCache) reads() *semaphore.Weighted {
	ic.once.Do(func() { ic.reading = semaphore.NewWeighted(ImageMemory) })
	return ic.reading
}

func (ic *imageCache) get(hash string) ([]byte, bool) {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	img := ic.m[hash]
	if img == nil {
		return nil, false
	}
	return img.data, true
}

func (ic *imageCache) add(hash string, data []byte) bool {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	if ic.m == nil {
		ic.m = map[string]*cachedImage{}
	}
	if img := ic.m[hash]; img != nil {
		return img.kept
	}
	if ic.size+len(data) > ImageCache {
		for k, img := range ic.m {
			if !img.kept {
				delete(ic.m, k)
				ic.size -= len(img.data)
			}
		}
	}
	kept := ic.size+len(data) <= ImageCache
	ic.m[hash] = &cachedImage{data: data, kept: kept}
	ic.size += len(data)
	return kept
}

func (c *Client) readImage(st transport.Stream) {
	held := int64(0)
	defer func() { c.images.reads().Release(held) }()
	b, data, err := session.ReadImageReserved(st, MaxImage, trplink.DecodeImage, func(size int) error {
		if err := c.images.reads().Acquire(c.ctx, int64(size)); err != nil {
			return err
		}
		held = int64(size)
		return nil
	})
	if err != nil {
		st.Abort(session.CodeOK)
		c.opts.Logf("trp: an image from the server failed: %v", err)
		return
	}
	if c.images.add(string(b.Hash), data) {
		_ = session.WriteImageHave(st, b.Hash)
	}
	_ = st.Close()
	c.opts.Logf("trp: got image %s (%d bytes) from the server", hex.EncodeToString(b.Hash[:4]), len(data))
	c.pmu.Lock()
	bridges := make([]*bridge, 0, len(c.bridges))
	for _, br := range c.bridges {
		bridges = append(bridges, br)
	}
	c.pmu.Unlock()
	for _, br := range bridges {
		br.mu.Lock()
		br.cond.Broadcast()
		br.mu.Unlock()
	}
}

func kittyTransmission(keys string, data []byte) []byte {
	b64 := base64.StdEncoding.EncodeToString(data)
	var out strings.Builder
	out.Grow(len(b64) + len(b64)/4096*16 + len(keys) + 16)
	for i := 0; i < len(b64) || i == 0; i += 4096 {
		end := min(i+4096, len(b64))
		more := "0"
		if end < len(b64) {
			more = "1"
		}
		out.WriteString("\x1b_G")
		if i == 0 && keys != "" {
			out.WriteString(keys)
			out.WriteByte(',')
		}
		out.WriteString("m=")
		out.WriteString(more)
		out.WriteByte(';')
		out.WriteString(b64[i:end])
		out.WriteString("\x1b\\")
	}
	return []byte(out.String())
}

func writeImage(w interface{ Write([]byte) (int, error) }, pane, keys string, data []byte) error {
	seq := kittyTransmission(keys, data)
	for len(seq) > 0 {
		n := min(len(seq), outputChunk)
		if err := tuiosession.WritePTYOutput(w, pane, seq[:n]); err != nil {
			return err
		}
		seq = seq[n:]
	}
	return nil
}
