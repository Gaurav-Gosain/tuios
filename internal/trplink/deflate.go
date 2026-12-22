package trplink

import (
	"bytes"
	"compress/flate"
	"errors"
	"io"
	"sync"
)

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
	errImageShort    = errors.New("trp: the image decodes to fewer bytes than its raw_size")
)

// DecodeImage decodes the chunks of an image sent with CompressImage. It
// refuses an image of another size than rawSize, and allocates no more than
// rawSize bytes for the result.
func DecodeImage(encoding string, wire []byte, rawSize int) ([]byte, error) {
	if encoding != "deflate" {
		return nil, errImageEncoding
	}
	r := flate.NewReader(bytes.NewReader(wire))
	defer r.Close()
	out := make([]byte, rawSize)
	_, err := io.ReadFull(r, out)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, errImageShort
	}
	if err != nil {
		return nil, err
	}
	var more [1]byte
	n, err := io.ReadFull(r, more[:])
	if n > 0 {
		return nil, errImageTooLarge
	}
	if !errors.Is(err, io.EOF) {
		return nil, err
	}
	return out, nil
}
