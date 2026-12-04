package frame

import (
	"errors"
	"io"
)

const minBuffer = 4096

// Reader reads frames from a stream. It keeps one buffer and reuses it, so a
// steady stream of frames allocates nothing.
type Reader struct {
	src   io.Reader
	buf   []byte
	start int
	end   int
	limit int
	err   error
}

// NewReader returns a Reader on src with a size limit of MaxSize.
func NewReader(src io.Reader) *Reader {
	return &Reader{src: src, limit: MaxSize}
}

// SetMaxSize sets the size limit for frame bodies. A value below 0 or above
// MaxSize means MaxSize. A frame with a longer body makes Next return
// ErrTooLarge.
func (r *Reader) SetMaxSize(n int) {
	if n < 0 || n > MaxSize {
		n = MaxSize
	}
	r.limit = n
}

// Reset makes r read from src and drops any buffered bytes. The buffer and the
// size limit stay.
func (r *Reader) Reset(src io.Reader) {
	r.src, r.start, r.end, r.err = src, 0, 0, nil
}

// Buffered returns the number of bytes read from the stream that no frame has
// consumed yet.
func (r *Reader) Buffered() int { return r.end - r.start }

// Next reads the next frame. The body is valid until the next call to Next or
// Reset. Next returns io.EOF when the stream ends between frames, an error
// that matches ErrTruncated when it ends inside a frame, ErrVarint and
// ErrTooLarge for a malformed header, and any other error from the stream.
// After an error every later call returns the same error.
func (r *Reader) Next() (Frame, error) {
	if r.err != nil {
		return Frame{}, r.err
	}
	for {
		f, rest, err := parse(r.buf[r.start:r.end], r.limit)
		if err == nil {
			r.start = r.end - len(rest)
			return f, nil
		}
		if !errors.Is(err, ErrTruncated) {
			r.err = err
			return Frame{}, err
		}
		if err := r.fill(); err != nil {
			if err == io.EOF && r.start != r.end {
				err = ErrTruncated
			}
			r.err = err
			return Frame{}, err
		}
	}
}

func (r *Reader) fill() error {
	if r.start > 0 {
		r.end = copy(r.buf, r.buf[r.start:r.end])
		r.start = 0
	}
	if r.end == len(r.buf) {
		r.grow()
	}
	for range 100 {
		n, err := r.src.Read(r.buf[r.end:])
		if n < 0 || n > len(r.buf)-r.end {
			return errors.New("trp/frame: invalid read count")
		}
		r.end += n
		if n > 0 {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return io.ErrNoProgress
}

func (r *Reader) grow() {
	n := min(max(2*len(r.buf), minBuffer), r.limit+MaxHeaderLen)
	buf := make([]byte, n)
	copy(buf, r.buf[:r.end])
	r.buf = buf
}
