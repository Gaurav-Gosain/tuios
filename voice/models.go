package voice

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

const base = "https://huggingface.co/TelegramMessenger/TinyASR/resolve/0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239/models/"

type asset struct {
	file               string
	size, packed       int64
	digest, compressed string
}

var files = [...]asset{
	{"en-ru-uk.tzf", 38257705, 33400935, "78ab8bfdf294829dcc804ec9403283bb9ce4e69483ea59812c49ea5934b7ee69", "5215d4e6c90b9c119f1267862d83833ba5b6ea9c28c5df4ebefe4265e26f2f53"},
	{"silero_vad.onnx", 2204103, 1936861, "f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31", "4f4fd094f7d05a852d037c5c190c91fd2c0b87047f4f788da63ad7322e7fbc13"},
}

// Store is an application-private directory for offline recognition.
type Store string

func (s Store) path(a asset) string { return filepath.Join(string(s), a.file) }

func (s Store) valid(a asset) bool {
	f, err := os.Open(s.path(a))
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, a.size+1))
	return err == nil && n == a.size && fmt.Sprintf("%x", h.Sum(nil)) == a.digest
}

// Open checks the installed files without network access.
func (s Store) Open(language string) (Stream, error) {
	for _, a := range files {
		if !s.valid(a) {
			return nil, ErrUnavailable
		}
	}
	return New(s.path(files[0]), s.path(files[1]), language)
}

// Install fetches missing or damaged files. The language pack covers en, ru and uk.
func (s Store) Install(ctx context.Context) error {
	return s.Download(ctx, nil)
}

// Download reports compressed bytes received, including files already installed.
func (s Store) Download(ctx context.Context, progress func(int64, int64)) error {
	var received, total int64
	for _, a := range files {
		total += a.packed
	}
	report := func(n int64) {
		received += n
		if progress != nil {
			progress(received, total)
		}
	}
	if err := os.MkdirAll(string(s), 0700); err != nil {
		return err
	}
	for _, a := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.valid(a) {
			report(a.packed)
			continue
		}
		req, err := http.NewRequestWithContext(ctx, "GET", base+a.file+".gz", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept-Encoding", "identity")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return fmt.Errorf("model download returned %d", res.StatusCode)
		}
		err = s.unpack(a, io.TeeReader(res.Body, byteCounter(report)))
		res.Body.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s Store) unpack(a asset, r io.Reader) error {
	packed := sha256.New()
	z, err := gzip.NewReader(io.TeeReader(io.LimitReader(r, a.packed+1), packed))
	if err != nil {
		return err
	}
	defer z.Close()
	f, err := os.CreateTemp(string(s), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(z, a.size+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n != a.size || fmt.Sprintf("%x", packed.Sum(nil)) != a.compressed || fmt.Sprintf("%x", h.Sum(nil)) != a.digest {
		return errors.New("The speech file failed verification. Download it again.") //nolint:staticcheck // the phone shows this sentence
	}
	return os.Rename(f.Name(), s.path(a))
}

type byteCounter func(int64)

func (count byteCounter) Write(b []byte) (int, error) {
	count(int64(len(b)))
	return len(b), nil
}
