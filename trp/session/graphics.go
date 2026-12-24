package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// ErrImageHash reports image bytes whose SHA-256 is not the hash in
// ImageBegin.
var ErrImageHash = errors.New("trp: the image bytes do not match their hash")

const imageChunk = 256 << 10

// SendImage writes one image on a graphics stream: ImageBegin, then
// ImageChunk frames with data. It sets b.Size and b.Hash from data.
func SendImage(st transport.Stream, b ImageBegin, data []byte) error {
	w := frame.NewWriter(st)
	sum := sha256.Sum256(data)
	b.Hash, b.Size = sum[:], uint64(len(data))
	if err := w.WriteFrame(frame.TypeImageBegin, b.Append(nil)); err != nil {
		return err
	}
	for off := 0; off < len(data); off += imageChunk {
		c := ImageChunk{Image: b.Image, Offset: uint64(off), Data: data[off:min(off+imageChunk, len(data))]}
		if err := w.WriteFrame(frame.TypeImageChunk, c.Append(nil)); err != nil {
			return err
		}
	}
	return nil
}

// SendImageEncoded writes one image on a graphics stream, as SendImage does,
// with the chunks carrying wire: data in encoding. Only a client that set the
// caps bit of the encoding may get one.
func SendImageEncoded(st transport.Stream, b ImageBegin, data []byte, encoding string, wire []byte) error {
	w := frame.NewWriter(st)
	sum := sha256.Sum256(data)
	b.Hash, b.Size, b.Encoding, b.RawSize = sum[:], uint64(len(wire)), encoding, uint64(len(data))
	if err := w.WriteFrame(frame.TypeImageBegin, b.Append(nil)); err != nil {
		return err
	}
	for off := 0; off < len(wire); off += imageChunk {
		c := ImageChunk{Image: b.Image, Offset: uint64(off), Data: wire[off:min(off+imageChunk, len(wire))]}
		if err := w.WriteFrame(frame.TypeImageChunk, c.Append(nil)); err != nil {
			return err
		}
	}
	return nil
}

// ImageDecoder decodes the chunks of an image that came in an encoding. It
// returns at most rawSize bytes.
type ImageDecoder func(encoding string, wire []byte, rawSize int) ([]byte, error)

// ReadImage reads one image from a graphics stream. It refuses an image of
// more than limit bytes, an image in an encoding, and image bytes that do not
// match their hash.
func ReadImage(st transport.Stream, limit int) (ImageBegin, []byte, error) {
	return ReadImageDecoded(st, limit, nil)
}

// ReadImageDecoded reads one image as ReadImage does, and decodes an image
// that came in an encoding with decode. Nil decode refuses every encoding.
func ReadImageDecoded(st transport.Stream, limit int, decode ImageDecoder) (ImageBegin, []byte, error) {
	return ReadImageReserved(st, limit, decode, nil)
}

// ReadImageReserved reads one image as ReadImageDecoded does. Before it reads
// or allocates the chunks it calls reserve with the most bytes the read holds
// at once: the chunks, and the decoded image when it came in an encoding. That
// is at most twice limit. Reserve can wait until other reads end, so a reader
// of many streams can bound what they hold together. An error from reserve
// ends the read.
func ReadImageReserved(st transport.Stream, limit int, decode ImageDecoder, reserve func(size int) error) (ImageBegin, []byte, error) {
	r := frame.NewReader(st)
	f, err := r.Next()
	if err != nil {
		return ImageBegin{}, nil, err
	}
	var b ImageBegin
	if f.Type != frame.TypeImageBegin || b.Decode(f.Body) != nil || len(b.Hash) != sha256.Size {
		return ImageBegin{}, nil, ErrProtocol
	}
	if b.Size > uint64(limit) || b.RawSize > uint64(limit) {
		return b, nil, frame.ErrTooLarge
	}
	if b.Encoding != "" && decode == nil {
		return b, nil, ErrProtocol
	}
	if reserve != nil {
		need := b.Size
		if b.Encoding != "" {
			need += b.RawSize
		}
		if err := reserve(int(need)); err != nil {
			return b, nil, err
		}
	}
	data := make([]byte, 0, b.Size)
	for uint64(len(data)) < b.Size {
		f, err := r.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return b, nil, err
		}
		var c ImageChunk
		if f.Type != frame.TypeImageChunk || c.Decode(f.Body) != nil || c.Offset != uint64(len(data)) || uint64(len(data)+len(c.Data)) > b.Size {
			return b, nil, ErrProtocol
		}
		data = append(data, c.Data...)
	}
	if b.Encoding != "" {
		if data, err = decode(b.Encoding, data, int(b.RawSize)); err != nil {
			return b, nil, err
		}
		if uint64(len(data)) != b.RawSize {
			return b, nil, ErrImageHash
		}
	}
	if sum := sha256.Sum256(data); !bytes.Equal(sum[:], b.Hash) {
		return b, nil, ErrImageHash
	}
	return b, data, nil
}

// WriteImageHave tells the sender of a graphics stream that the client holds
// the images with these hashes.
func WriteImageHave(st transport.Stream, hashes ...[]byte) error {
	m := ImageHave{Hashes: hashes}
	return frame.NewWriter(st).WriteFrame(frame.TypeImageHave, m.Append(nil))
}

// ReadImageHave reads an ImageHave frame.
func ReadImageHave(st transport.Stream) (ImageHave, error) {
	f, err := frame.NewReader(st).Next()
	if err != nil {
		return ImageHave{}, err
	}
	var m ImageHave
	if f.Type != frame.TypeImageHave || m.Decode(f.Body) != nil {
		return ImageHave{}, ErrProtocol
	}
	return m, nil
}
