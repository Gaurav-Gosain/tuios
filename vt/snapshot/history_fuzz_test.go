package snapshot

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
	"tuios.dev/vt/vtgen"
)

const (
	storedLinkURL    = 2083
	storedLinkParams = 256
)

type wireRow struct {
	cells   []CellState
	wrapped bool
	padded  bool
}

func newWireRow(line uv.Line, wrapped, padded bool) wireRow {
	r := wireRow{cells: make([]CellState, len(line)), wrapped: wrapped, padded: padded}
	for x := range line {
		c := line[x]
		vt.BlankSixelCell(&c)
		if vt.LinkURIDecodedLen(c.Link.URL) > storedLinkURL || len(c.Link.Params) > storedLinkParams {
			c.Link = uv.Link{}
		}
		r.cells[x] = CellOf(&c)
	}
	for n := len(r.cells); n > 0 && r.cells[n-1] == blankCellState; n = len(r.cells) {
		r.cells = r.cells[:n-1]
	}
	return r
}

func historyWireRow(t vt.Terminal, i int) wireRow {
	wrapped, _ := t.ScrollbackSoftWrapped(i)
	return newWireRow(t.ScrollbackLine(i), wrapped, t.ScrollbackPadded(i))
}

func mainWireRow(t vt.Terminal, y int) wireRow {
	at, alt := t.CellAt, t.IsAltScreen()
	if alt {
		at = t.MainCellAt
	}
	line := make(uv.Line, t.Width())
	for x := range line {
		line[x] = uv.EmptyCell
		if c := at(x, y); c != nil {
			line[x] = *c
		}
	}
	if tails, ok := t.(interface{ MainRowTail(int) uv.Line }); ok {
		line = append(line, tails.MainRowTail(y)...)
	}
	if alt {
		return newWireRow(line, false, false)
	}
	wrapped, _ := t.RowSoftWrapped(y)
	return newWireRow(line, wrapped, t.RowPadded(y))
}

func diffWireRow(got, want wireRow) error {
	if got.wrapped != want.wrapped || got.padded != want.padded {
		return fmt.Errorf("wrapped %v and padded %v, want %v and %v", got.wrapped, got.padded, want.wrapped, want.padded)
	}
	if len(got.cells) != len(want.cells) {
		return fmt.Errorf("%d used cells, want %d", len(got.cells), len(want.cells))
	}
	for x := range want.cells {
		if got.cells[x] != want.cells[x] {
			return fmt.Errorf("cell %d is %+v, want %+v", x, got.cells[x], want.cells[x])
		}
	}
	return nil
}

func pagesHoldTheHistory(src vt.Terminal, limit int) error {
	base, ok := src.ScrollbackBase()
	if !ok {
		return nil
	}
	want, palette := base+int64(src.ScrollbackLen()), vt.New(1, 1)
	for before := want; before > base; {
		page, finish := CaptureHistoryPage(src, before, limit)
		finish()
		if page.Len() == 0 || page.First+int64(page.Len()) != before {
			return fmt.Errorf("a page of %d rows from %d, want it to end at %d", page.Len(), page.First, before)
		}
		var bad error
		err := page.Lines(palette, func(number int64, line uv.Line, wrapped, padded bool) {
			if bad == nil {
				bad = diffWireRow(newWireRow(line, wrapped, padded), historyWireRow(src, int(number-base)))
				if bad != nil {
					bad = fmt.Errorf("row %d of a page: %w", number, bad)
				}
			}
		})
		if err != nil {
			return err
		}
		if bad != nil {
			return bad
		}
		before = page.First
	}
	return nil
}

func savedHistoryComesBack(src vt.Terminal, lines int) error {
	var want []wireRow
	for i := max(src.ScrollbackLen()-lines, 0); i < src.ScrollbackLen(); i++ {
		want = append(want, historyWireRow(src, i))
	}
	used := len(want)
	for y := range src.Height() {
		want = append(want, mainWireRow(src, y))
		if len(want[len(want)-1].cells) > 0 || !src.IsAltScreen() && y == src.CursorPosition().Y {
			used = len(want)
		}
	}
	want = want[:used]
	if used > 0 {
		want[used-1].wrapped, want[used-1].padded = false, false
	}

	st := CaptureHistory(src, 2*lines).State(lines)
	dst := vt.New(st.Width, st.Height)
	if err := ApplyHistory(dst, st); err != nil {
		return err
	}
	for i, w := range want {
		var got wireRow
		if n := dst.ScrollbackLen(); i < n {
			got = historyWireRow(dst, i)
		} else if i-n < dst.Height() {
			got = mainWireRow(dst, i-n)
		} else {
			return fmt.Errorf("saved row %d of %d is gone", i, len(want))
		}
		if err := diffWireRow(got, w); err != nil {
			return fmt.Errorf("saved row %d of %d: %w", i, len(want), err)
		}
	}
	return nil
}

func savedAndPaged(s vtgen.Script, lines, limit int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	src := vt.New(40, 12)
	for _, seq := range s {
		if seq.Kind == "resize" {
			src.Resize(seq.Cols, seq.Rows)
		} else {
			_, _ = src.Write([]byte(seq.Bytes))
		}
	}
	if err := pagesHoldTheHistory(src, limit); err != nil {
		return err
	}
	return savedHistoryComesBack(src, lines)
}

// FuzzSavedHistoryComesBack reads the history of a pane in the two packed
// forms the daemon uses, the pages it sends to a client and the state it
// saves to disk. The rows, their styles, links and wrap flags must be the
// ones the pane holds.
func FuzzSavedHistoryComesBack(f *testing.F) {
	for _, seed := range []string{"", "tuios", "the quick brown fox", "\x01\x02\x03", "\xe4\xb8\x96"} {
		f.Add([]byte(seed), uint16(1000), uint8(64))
	}
	f.Add([]byte("few lines"), uint16(3), uint8(1))
	f.Fuzz(func(t *testing.T, data []byte, lines uint16, limit uint8) {
		var script vtgen.Script
		r := rand.New(rand.NewPCG(uint64(lines), uint64(limit)))
		for i, seq := range vtgen.FromBytes(data).Script(60) {
			if i%20 == 0 {
				rows := r.IntN(300)
				var b strings.Builder
				for n := range rows {
					fmt.Fprintf(&b, "%d%s\r\n", n, strings.Repeat(" a line of text 漢", 1+n%4))
				}
				script = append(script, vtgen.Seq{Kind: "text", Bytes: b.String(), Desc: fmt.Sprintf("%d lines", rows)})
			}
			script = append(script, seq)
		}
		check := func(s vtgen.Script) error { return savedAndPaged(s, int(lines)%2000, 1+int(limit)) }
		if err := check(script); err != nil {
			small := vtgen.Shrink(script, func(s vtgen.Script) bool { return check(s) != nil })
			t.Fatalf("%v\n\nreduced to %d steps, %v:\n%s", err, len(small), check(small), small)
		}
	})
}
