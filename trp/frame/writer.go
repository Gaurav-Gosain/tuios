package frame

import "io"

const copyLimit = 32 << 10

// Writer writes frames to a stream. Each call to WriteFrame hands the frame to
// the stream before it returns, in one write when the body is at most 32 KiB.
// The Writer keeps no bytes between calls, so it needs no flush.
type Writer struct {
	dst io.Writer
	buf []byte
	err error
}

// NewWriter returns a Writer on dst.
func NewWriter(dst io.Writer) *Writer { return &Writer{dst: dst} }

// Reset makes w write to dst and clears a stored error.
func (w *Writer) Reset(dst io.Writer) { w.dst, w.err = dst, nil }

// WriteFrame writes one frame of type t. It returns ErrTooLarge, and writes
// nothing, when body is longer than MaxSize. After a write error every later
// call returns the same error, because the stream may hold part of a frame.
func (w *Writer) WriteFrame(t Type, body []byte) error {
	if w.err != nil {
		return w.err
	}
	if len(body) > MaxSize {
		return ErrTooLarge
	}
	w.buf = AppendHeader(w.buf[:0], t, len(body))
	if len(body) <= copyLimit {
		w.buf = append(w.buf, body...)
		return w.write(w.buf)
	}
	if err := w.write(w.buf); err != nil {
		return err
	}
	return w.write(body)
}

func (w *Writer) write(b []byte) error {
	n, err := w.dst.Write(b)
	if err == nil && n < len(b) {
		err = io.ErrShortWrite
	}
	w.err = err
	return err
}
