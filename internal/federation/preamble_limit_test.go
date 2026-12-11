package federation

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

type endlessLine struct{ n int }

func (r *endlessLine) Read(p []byte) (int, error) {
	if r.n >= 4<<20 {
		return 0, io.EOF
	}
	p = p[:min(len(p), 4<<20-r.n)]
	for i := range p {
		p[i] = 'A'
	}
	r.n += len(p)
	return len(p), nil
}

// TestAnEndlessLineBeforeThePreambleStopsAtTheLimit: the scan for the link
// preamble counted bytes only at the end of a line. A remote end that sent
// one line with no end made the reader take and keep everything it sent, so
// a host on the link could fill the memory of this machine. The scan must
// stop near preambleScanLimit, line end or not.
func TestAnEndlessLineBeforeThePreambleStopsAtTheLimit(t *testing.T) {
	src := &endlessLine{}
	if _, err := readPreamble(bufio.NewReader(src)); !errors.Is(err, ErrNoPreamble) {
		t.Fatalf("got %v, want ErrNoPreamble", err)
	}
	if src.n > 4*preambleScanLimit {
		t.Fatalf("ASSERTION: the scan read %d bytes of one line, want at most %d", src.n, 4*preambleScanLimit)
	}
}

// TestThePreambleIsFoundAfterLongLines: lines longer than the read buffer
// before the limit still let the preamble through.
func TestThePreambleIsFoundAfterLongLines(t *testing.T) {
	long := make([]byte, 5000)
	for i := range long {
		long[i] = 'b'
	}
	in := string(long) + "\r\nmotd line\n" + LinkPreamble + "\n"
	if _, err := readPreamble(bufio.NewReaderSize(strings.NewReader(in), 16)); err != nil {
		t.Fatalf("the preamble after a long line was not found: %v", err)
	}
}
