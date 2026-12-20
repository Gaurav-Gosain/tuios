package trplink

import (
	"bytes"
	"compress/flate"
	"errors"
	"io"
	"sync"
)

// deflateLevel 2 measured within 4% of zstd's fastest level on chafa
// frames and photos, at about 1.5x its encode time, without the 418 KB a
// zstd package adds to the binary.
const deflateLevel = 2

var deflateWriters = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(nil, deflateLevel)
	return w
}}

// CompressImage returns raw image bytes compressed with deflate, or nil
// when compression saves less than a tenth of them.
func CompressImage(data []byte) []byte {
	if len(data) < 4096 {
		return nil
	}
	var buf bytes.Buffer
	buf.Grow(len(data) / 2)
	w := deflateWriters.Get().(*flate.Writer)
	defer deflateWriters.Put(w)
	w.Reset(&buf)
	if _, err := w.Write(data); err != nil {
		return nil
	}
	if err := w.Close(); err != nil {
		return nil
	}
	if buf.Len() > len(data)-len(data)/10 {
		return nil
	}
	return buf.Bytes()
}

var (
	errImageEncoding = errors.New("trp: the image came in an encoding this client does not read")
	errImageTooLarge = errors.New("trp: the image decodes to more bytes than its raw_size")
)

// DecodeImage decodes the chunks of an image sent with CompressImage. It
// refuses more than rawSize bytes.
func DecodeImage(encoding string, wire []byte, rawSize int) ([]byte, error) {
	if encoding != "deflate" {
		return nil, errImageEncoding
	}
	r := flate.NewReader(bytes.NewReader(wire))
	defer r.Close()
	out := bytes.NewBuffer(make([]byte, 0, rawSize))
	if _, err := io.Copy(out, io.LimitReader(r, int64(rawSize)+1)); err != nil {
		return nil, err
	}
	if out.Len() > rawSize {
		return nil, errImageTooLarge
	}
	return out.Bytes(), nil
}
