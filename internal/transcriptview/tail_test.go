package transcriptview

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"reflect"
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

// TestTheLastEntryNeedsLittleOfTheFile: the last entry of a transcript is the
// same as in a read of more entries, also next to records of any size, and it
// takes one small read.
func TestTheLastEntryNeedsLittleOfTheFile(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	lines := map[string][]string{
		FormatClaude: {
			`{"type":"assistant","uuid":"u%d","message":{"id":"m","role":"assistant","content":[{"type":"text","text":"%s"},{"type":"tool_use","id":"t%[1]d","name":"Bash","input":{"command":"make"}}]}}`,
			`{"type":"user","uuid":"u%d","message":{"content":[{"type":"tool_result","tool_use_id":"t%[1]d","content":"%[2]s"}]}}`,
			`{"type":"progress","n":%d,"data":"%s"}`,
			`{"broken":%d,"%s`,
		},
		FormatCodex: {
			`{"type":"response_item","payload":{"type":"function_call","call_id":"c%d","name":"shell","arguments":"{\"command\":\"%s\"}"}}`,
			`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c%d","output":"%s"}}`,
			`{"type":"response_item","payload":{"type":"message","role":"assistant","id":"%d","content":[{"type":"output_text","text":"%s"}]}}`,
			`{"type":"unknown","n":%d,"data":"%s"}`,
		},
	}
	for format, kinds := range lines {
		fm, _ := lookupFormat(format)
		small := 0
		for range 300 {
			var b strings.Builder
			for i := range r.IntN(12) {
				size := []int{10, 1000, 30_000, 70_000, 300_000}[r.IntN(5)]
				fmt.Fprintf(&b, kinds[r.IntN(len(kinds))]+"\n", i, strings.Repeat("x", size))
			}
			if r.IntN(3) == 0 {
				b.WriteString(`{"type":"half`)
			}
			src := &countedReader{r: bytes.NewReader([]byte(b.String()))}
			read := func(limit int) Page {
				src.read = 0
				rd := &reader{src: src, size: int64(b.Len()), opts: Options{Format: format, Limit: limit, MaxBytes: DefaultMaxBytes}, fm: fm, lcsLeft: LCSCellsPerCall}
				page, err := rd.newest("id")
				if err != nil {
					t.Fatal(err)
				}
				return page
			}
			more := read(tailMax)
			last := read(1)
			if src.read > int64(b.Len()) {
				t.Fatalf("read %d bytes of a file of %d", src.read, b.Len())
			}
			if src.read <= scanLast && b.Len() > 4*scanLast {
				small++
			}
			if last.Cursor != more.Cursor || len(last.Entries) != min(1, len(more.Entries)) {
				t.Fatalf("%s: %d entries to %s, want the last of %d to %s", format, len(last.Entries), last.Cursor, len(more.Entries), more.Cursor)
			}
			if n := len(more.Entries); n > 0 {
				want := more.Entries[n-1]
				if (last.Older != "") != (n > 1 || more.Older != "") {
					t.Fatalf("%s: older is %q with %d entries", format, last.Older, n)
				}
				if got := last.Entries[0]; got.ID != want.ID || got.Kind != want.Kind || want.Kind != KindToolCall && !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: the last entry is %+v, want %+v", format, got, want)
				}
			}
		}
		if small < 20 {
			t.Errorf("%s: %d of the files took one small read", format, small)
		}
	}
}
