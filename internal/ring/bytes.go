package ring

// Bytes keeps the last bytes written to it, up to a limit. Its array starts at
// 1 KiB and doubles as writes need room, up to the limit. After that a write
// overwrites the oldest bytes in place, so it never copies what it holds.
type Bytes struct {
	limit int
	buf   []byte
	start int
	n     int
}

// NewBytes returns a ring that holds at most limit bytes.
func NewBytes(limit int) *Bytes {
	return &Bytes{limit: max(limit, 1)}
}

// Limit returns the most bytes the ring holds. A nil ring holds nothing, and
// its Len, Cap, Limit and Slice report so.
func (b *Bytes) Limit() int {
	if b == nil {
		return 0
	}
	return b.limit
}

// Len returns the number of bytes held.
func (b *Bytes) Len() int {
	if b == nil {
		return 0
	}
	return b.n
}

// Cap returns the size of the array in use.
func (b *Bytes) Cap() int {
	if b == nil {
		return 0
	}
	return len(b.buf)
}

// Write appends p and drops the oldest bytes past the limit.
func (b *Bytes) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	if len(p) >= b.limit {
		p = p[len(p)-b.limit:]
		if len(b.buf) < b.limit {
			b.buf = make([]byte, b.limit)
		}
		copy(b.buf, p)
		b.start, b.n = 0, len(p)
		return
	}
	if b.n+len(p) > len(b.buf) && len(b.buf) < b.limit {
		b.grow(b.n + len(p))
	}
	size := len(b.buf)
	end := (b.start + b.n) % size
	k := copy(b.buf[end:], p)
	copy(b.buf, p[k:])
	b.n += len(p)
	if b.n > size {
		b.start = (b.start + b.n - size) % size
		b.n = size
	}
}

func (b *Bytes) grow(need int) {
	size := max(len(b.buf), 1024)
	for size < need && size < b.limit {
		size *= 2
	}
	size = min(size, b.limit)
	next := make([]byte, size)
	a, c := b.Slice(0, b.n)
	k := copy(next, a)
	copy(next[k:], c)
	b.buf, b.start = next, 0
}

// Slice returns the held bytes from offset from to offset to, counted from
// the oldest byte held, as two parts that follow each other. The parts point
// into the ring and stay valid until the next Write.
func (b *Bytes) Slice(from, to int) (head, tail []byte) {
	if b == nil {
		return nil, nil
	}
	from, to = max(from, 0), min(to, b.n)
	if from >= to {
		return nil, nil
	}
	size := len(b.buf)
	i, j := (b.start+from)%size, (b.start+to)%size
	if i < j {
		return b.buf[i:j], nil
	}
	return b.buf[i:], b.buf[:j]
}

// AppendTo appends the held bytes from offset from to offset to onto dst.
func (b *Bytes) AppendTo(dst []byte, from, to int) []byte {
	head, tail := b.Slice(from, to)
	dst = append(dst, head...)
	return append(dst, tail...)
}

// Reset drops what the ring holds and keeps the array.
func (b *Bytes) Reset() {
	b.start, b.n = 0, 0
}
