package transcriptview

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

type countedReader struct {
	r    *bytes.Reader
	read int64
}

func (c *countedReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.read += int64(n)
	return n, err
}

// TestTheTailIsReadOnce: large tool results make the search for the newest
// entries go far back. No byte of the file is read twice.
func TestTheTailIsReadOnce(t *testing.T) {
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t%d","content":"%s"}]}}`+"\n", i, strings.Repeat("x", 300_000))
	}
	src := &countedReader{r: bytes.NewReader([]byte(b.String()))}
	fm, _ := lookupFormat(FormatClaude)
	r := &reader{src: src, size: int64(b.Len()), opts: Options{Limit: 200, MaxBytes: DefaultMaxBytes}, fm: fm, lcsLeft: LCSCellsPerCall}
	page, err := r.newest("id")
	if err != nil || len(page.Entries) != 60 {
		t.Fatalf("the page has %d entries, %v", len(page.Entries), err)
	}
	if src.read > int64(b.Len()) {
		t.Errorf("read %d bytes of a file of %d", src.read, b.Len())
	}

	src.read, r.opts.Limit = 0, tailMax
	r.opts.Enough = func(e []Entry) bool { return len(e) > 0 }
	if page, err = r.newest("id"); err != nil || len(page.Entries) == 0 || src.read > scanFirst {
		t.Errorf("a search that has enough gives %d entries after %d bytes, %v", len(page.Entries), src.read, err)
	}
}
