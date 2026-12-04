// Package frame reads and writes TRP frames.
//
// A frame is a varint type, a varint body length, then the body:
//
//	frame = type:varint length:varint body:length bytes
//
// The varints are protobuf varints in their shortest form. The body is a
// protobuf message for every type except PaneOutput, whose body is raw VT
// bytes. A body is at most MaxSize bytes. A frame of a type the reader does
// not know is still read whole, so the caller can skip it by its type.
//
// A Reader reads frames from a stream and a Writer writes them. Parse and
// Append work on one buffer, for datagrams and for callers that build a
// frame in place. Neither Reader nor Writer is safe for concurrent use: a
// stream has one reader and one writer.
package frame

import (
	"errors"
	"io"
)

// MaxSize is the largest frame body in bytes. A sender splits a larger
// payload into several frames.
const MaxSize = 1 << 20

// MaxHeaderLen is the longest frame header: two 64-bit varints.
const MaxHeaderLen = 2 * MaxVarintLen

var (
	// ErrTooLarge means a frame body is longer than the reader's size limit.
	// The reader cannot find the next frame after it, so the stream is lost.
	ErrTooLarge = errors.New("trp/frame: frame body is too large")
	// ErrVarint means a header varint is not in its shortest form or does not
	// fit in 64 bits.
	ErrVarint = errors.New("trp/frame: malformed varint")
	// ErrTruncated means the input ends inside a frame.
	ErrTruncated error = truncatedError{}
)

type truncatedError struct{}

func (truncatedError) Error() string { return "trp/frame: input ends inside a frame" }

func (truncatedError) Is(target error) bool { return target == io.ErrUnexpectedEOF }

// Frame is one decoded frame. Body aliases the buffer it was read from: from
// a Reader it is valid until the next call to Next, from Parse as long as the
// input buffer.
type Frame struct {
	Type Type
	Body []byte
}

// HeaderLen returns the length of the header of a frame of type t with an
// n-byte body.
func HeaderLen(t Type, n int) int { return varintLen(uint64(t)) + varintLen(uint64(n)) }

// AppendHeader appends the header of a frame of type t with an n-byte body to
// dst. The caller appends the n body bytes after it.
func AppendHeader(dst []byte, t Type, n int) []byte {
	return appendVarint(appendVarint(dst, uint64(t)), uint64(n))
}

// Append appends a whole frame to dst. It returns ErrTooLarge when body is
// longer than MaxSize, and dst unchanged.
func Append(dst []byte, t Type, body []byte) ([]byte, error) {
	if len(body) > MaxSize {
		return dst, ErrTooLarge
	}
	return append(AppendHeader(dst, t, len(body)), body...), nil
}

// Parse decodes the frame at the start of b, with a size limit of MaxSize. It
// returns the frame and the bytes after it. It returns ErrTruncated when b
// ends inside the frame. A datagram holds whole frames, so a truncated
// datagram is malformed.
func Parse(b []byte) (f Frame, rest []byte, err error) {
	return parse(b, MaxSize)
}

func parse(b []byte, limit int) (Frame, []byte, error) {
	t, n, err := readVarint(b)
	if err != nil {
		return Frame{}, b, err
	}
	if n == 0 {
		return Frame{}, b, ErrTruncated
	}
	size, m, err := readVarint(b[n:])
	if err != nil {
		return Frame{}, b, err
	}
	if m == 0 {
		return Frame{}, b, ErrTruncated
	}
	if size > uint64(limit) {
		return Frame{}, b, ErrTooLarge
	}
	h := n + m
	if uint64(len(b)-h) < size {
		return Frame{}, b, ErrTruncated
	}
	end := h + int(size)
	return Frame{Type: Type(t), Body: b[h:end:end]}, b[end:], nil
}
