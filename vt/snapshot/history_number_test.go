package snapshot

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

// A snapshot carries the history's numbering (State.ScrollbackBase), so a
// client emulator built from it, which keeps less history than its daemon,
// gives each line the number the daemon's gives it. Ways it can go wrong:
//   - a fresh emulator starts its numbering at zero;
//   - an emulator that already holds history and is handed only the missing
//     lines keeps its own numbering, which drifted while it was away;
//   - a snapshot from a backend that does not count, or from an older
//     daemon, overwrites the emulator's numbering with zero.
func TestSnapshotCarriesHistoryNumbers(t *testing.T) {
	if _, ok := vt.NewWithScrollback(1, 1, 1).ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	src := vt.NewWithScrollback(30, 4, 500)
	write := func(from, to int) {
		var b strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, "line %d\r\n", i)
		}
		_, _ = src.Write([]byte(b.String()))
	}
	baseOf := func(e vt.Terminal) int64 {
		b, ok := e.ScrollbackBase()
		if !ok {
			t.Fatal("the emulator does not number its history")
		}
		return b
	}
	end := func(e vt.Terminal) int64 { return baseOf(e) + int64(e.ScrollbackLen()) }
	text := func(e vt.Terminal, n int64) string {
		var b strings.Builder
		for _, c := range e.ScrollbackLine(int(n - baseOf(e))) {
			b.WriteString(c.Content)
		}
		return strings.TrimRight(b.String(), " ")
	}
	check := func(step string, dst vt.Terminal) {
		t.Helper()
		if end(dst) != end(src) {
			t.Fatalf("%s: the history ends at %d here and at %d at the source", step, end(dst), end(src))
		}
		for n := baseOf(dst); n < end(dst); n++ {
			if got, want := text(dst, n), text(src, n); got != want {
				t.Fatalf("%s: line %d is %q here and %q at the source", step, n, got, want)
			}
		}
	}

	write(0, 600)
	src.ClearScrollback()
	write(600, 640)

	dst := vt.NewWithScrollback(30, 4, 10)
	if err := Apply(dst, Capture(src, 30, 4, 0, 0)); err != nil {
		t.Fatal(err)
	}
	check("a fresh emulator", dst)

	write(640, 700)
	if err := Apply(dst, Capture(src, 30, 4, 0, dst.ScrollbackLen())); err != nil {
		t.Fatal(err)
	}
	check("an emulator that held history", dst)

	b := new(strings.Builder)
	for i := 700; i < 730; i++ {
		fmt.Fprintf(b, "line %d\r\n", i)
	}
	_, _ = src.Write([]byte(b.String()))
	_, _ = dst.Write([]byte(b.String()))
	check("the same output to both", dst)

	for before := baseOf(dst); ; {
		page, finish := CaptureHistoryPage(src, before, 64)
		finish()
		if page.Len() == 0 {
			if before != baseOf(src) {
				t.Fatalf("an empty page before line %d, and the source's oldest is %d", before, baseOf(src))
			}
			break
		}
		if got := page.First + int64(page.Len()); got != before {
			t.Fatalf("a page asked for lines before %d ends before %d", before, got)
		}
		next := page.First
		if err := page.Lines(dst, func(n int64, line uv.Line, _, _ bool) {
			var b strings.Builder
			for _, c := range line {
				b.WriteString(c.Content)
			}
			if got, want := strings.TrimRight(b.String(), " "), text(src, n); got != want {
				t.Fatalf("line %d of a page is %q, the source holds %q", n, got, want)
			}
			if n != next {
				t.Fatalf("a page gave line %d where %d was next", n, next)
			}
			next++
		}); err != nil {
			t.Fatal(err)
		}
		before = page.First
	}

	if st := Capture(src, 30, 4, 0, 0); st.ScrollbackEpoch != src.ScrollbackEpoch() {
		t.Fatalf("the snapshot carries epoch %d, the source is in %d", st.ScrollbackEpoch, src.ScrollbackEpoch())
	}
	page, finish := CaptureHistoryPage(src, end(src), 8)
	finish()
	if page.Epoch != src.ScrollbackEpoch() {
		t.Fatalf("the page carries epoch %d, the source is in %d", page.Epoch, src.ScrollbackEpoch())
	}
	for _, before := range []int64{math.MaxInt64, math.MinInt64} {
		p, finish := CaptureHistoryPage(src, before, 8)
		finish()
		if before == math.MaxInt64 && (p.Len() != 8 || p.First+8 != end(src)) {
			t.Fatalf("a page before line %d holds %d lines from %d, want the newest 8", before, p.Len(), p.First)
		}
		if before == math.MinInt64 && p.Len() != 0 {
			t.Fatalf("a page before line %d holds %d lines", before, p.Len())
		}
	}

	unnumbered := Capture(src, 30, 4, 0, 0)
	unnumbered.ScrollbackNumbered, unnumbered.ScrollbackBase = false, 0
	keep := vt.NewWithScrollback(30, 4, 10)
	keep.SetScrollbackBase(77)
	if err := Apply(keep, unnumbered); err != nil {
		t.Fatal(err)
	}
	if got := baseOf(keep); got < 77 {
		t.Fatalf("a snapshot without numbers set the base to %d, want it kept from 77", got)
	}

	saved := CaptureHistory(src, 50).State(50)
	restored := vt.NewWithScrollback(30, 4, 500)
	if err := ApplyHistory(restored, saved); err != nil {
		t.Fatal(err)
	}
	for n := baseOf(restored); n < min(end(restored), end(src)); n++ {
		if got, want := text(restored, n), text(src, n); got != want {
			t.Fatalf("restored line %d is %q, the source held %q", n, got, want)
		}
	}

	if err := Apply(dst, Capture(restored, 30, 4, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got := baseOf(dst) + int64(dst.ScrollbackLen()); got != end(restored) {
		t.Fatalf("the client's history ends at %d, the restored pane's at %d", got, end(restored))
	}
	big := vt.NewWithScrollback(30, 4, 1000)
	if err := Apply(big, Capture(src, 30, 4, 1000, 0)); err != nil {
		t.Fatal(err)
	}
	fresh := vt.NewWithScrollback(30, 4, 500)
	if err := ApplyHistory(fresh, func() *State {
		st := CaptureHistory(src, 20).State(20)
		st.ScrollbackNumbered, st.ScrollbackBase = false, 0
		return st
	}()); err != nil {
		t.Fatal(err)
	}
	if err := Apply(big, Capture(fresh, 30, 4, 0, big.ScrollbackLen())); err != nil {
		t.Fatal(err)
	}
	if b := baseOf(big); b >= 0 {
		t.Fatalf("a client that holds more history than its source numbered has base %d, want below zero", b)
	}
	page, finish = CaptureHistoryPage(fresh, baseOf(big)+10, 64)
	finish()
	if page.Len() != 0 {
		t.Fatalf("a page of lines the source never held has %d lines", page.Len())
	}
}

func TestNumberedSnapshotHistory(t *testing.T) {
	const width, height, limit = 20, 3, 10
	for _, tc := range []struct {
		name             string
		hidden, window   int
		replace, corrupt bool
		want             int
	}{
		{name: "joins a full ring", hidden: 3, window: limit, want: limit},
		{name: "replaces a gapped suffix", hidden: 12, window: 4, want: 4},
		{name: "replaces coincident ends", window: 4, replace: true, want: 4},
		{name: "preserves history on malformed replacement", window: 4, replace: true, corrupt: true, want: limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, dst := vt.NewWithScrollback(width, height, limit), vt.NewWithScrollback(width, height, limit)
			t.Cleanup(func() { _ = src.Close(); _ = dst.Close() })
			if _, ok := src.ScrollbackBase(); !ok {
				t.Skip("this backend does not number its history")
			}
			write := func(term vt.Terminal, first, count int, prefix string) {
				for i := first; i < first+count; i++ {
					_, _ = term.Write(fmt.Appendf(nil, "%s %d\r\n", prefix, i))
				}
			}
			const initial = 30
			write(dst, 0, initial, "row")
			if tc.replace {
				write(src, 0, initial, "replacement")
			} else {
				write(src, 0, initial+tc.hidden, "row")
			}
			have := 0
			if !tc.replace {
				have = max(0, limit-tc.hidden)
			}
			st, finish := CapturePacked(src, width, height, tc.window, have)
			finish()
			before, _ := dst.ScrollbackBase()
			oldest := dst.ScrollbackLine(0).String()
			if tc.corrupt {
				st.PackedScrollback = st.PackedScrollback[:len(st.PackedScrollback)-1]
			}
			err := ApplyNumbered(dst, st, tc.replace)
			if (err != nil) != tc.corrupt {
				t.Fatalf("apply: %v", err)
			}
			if n := dst.ScrollbackLen(); n != tc.want {
				t.Fatalf("client retains %d history rows, want %d", n, tc.want)
			}
			base, _ := dst.ScrollbackBase()
			if tc.corrupt {
				if base != before || dst.ScrollbackLine(0).String() != oldest {
					t.Fatal("a malformed replacement changed the old history")
				}
				return
			}
			srcBase, _ := src.ScrollbackBase()
			for i := range dst.ScrollbackLen() {
				want := src.ScrollbackLine(int(base-srcBase) + i).String()
				if got := dst.ScrollbackLine(i).String(); got != want {
					t.Fatalf("history at %d is %q, want %q", base+int64(i), got, want)
				}
			}
		})
	}
}

func TestNumberedIdleSnapshotKeepsHistoryWrapAndPadding(t *testing.T) {
	e := vt.NewWithScrollback(20, 3, 10)
	t.Cleanup(func() { _ = e.Close() })
	if _, ok := e.ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	_, _ = e.Write([]byte("1234567890123456789界\r\nC\r\n"))
	last := e.ScrollbackLen() - 1
	if wrapped, _ := e.ScrollbackSoftWrapped(last); !wrapped || !e.ScrollbackPadded(last) {
		t.Fatal("fixture does not hold a wrapped and padded history row")
	}
	st, finish := CapturePacked(e, 20, 3, 0, e.ScrollbackLen())
	finish()
	if err := ApplyNumbered(e, st, false); err != nil {
		t.Fatal(err)
	}
	if wrapped, _ := e.ScrollbackSoftWrapped(last); !wrapped || !e.ScrollbackPadded(last) {
		t.Fatal("idle restore dropped the retained row's wrap or padding")
	}
}

func TestInvalidNumberedHistoryLeavesTerminalIntact(t *testing.T) {
	e := vt.NewWithScrollback(20, 3, 10)
	t.Cleanup(func() { _ = e.Close() })
	if _, ok := e.ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	_, _ = e.Write([]byte("FIRST\r\n1234567890123456789界\r\nC\r\n"))
	last := e.ScrollbackLen() - 1
	if wrapped, _ := e.ScrollbackSoftWrapped(last); !wrapped || !e.ScrollbackPadded(last) {
		t.Fatal("fixture does not hold a wrapped and padded history row")
	}
	state, finish := CapturePacked(e, 20, 3, 0, 0)
	finish()
	state.Width -= 10
	state.Height += 4
	invalid := []struct {
		name string
		edit func(*State)
	}{
		{"out-of-range row count", func(s *State) { s.PackedScrollback = binary.AppendUvarint(nil, math.MaxInt) }},
		{"zero undercounts packed rows", func(s *State) { s.PackedScrollback = append([]byte{0}, s.PackedScrollback[1:]...) }},
		{"one undercounts packed rows", func(s *State) { s.PackedScrollback = append([]byte{1}, s.PackedScrollback[1:]...) }},
		{"missing styles", func(s *State) { s.Styles = nil }},
		{"mixed forms", func(s *State) {
			s.PackedScrollback = nil
			s.Scrollback = [][]CellState{{{Content: "x", Width: 1}}}
		}},
		{"zero-width packed row", func(s *State) { s.PackedScrollback = []byte{1, 0, 0} }},
		{"zero-width unpacked row", func(s *State) {
			s.Styles, s.PackedScrollback = nil, nil
			s.Scrollback = [][]CellState{{}}
		}},
		{"oversized unpacked row", func(s *State) {
			s.Styles, s.PackedScrollback = nil, nil
			s.Scrollback = [][]CellState{make([]CellState, maxPackedRowWidth+1)}
		}},
		{"overflowing end", func(s *State) { s.ScrollbackBase = math.MaxInt64 }},
		{"oversized run", func(s *State) {
			s.PackedScrollback = append(binary.AppendUvarint([]byte{1, 2, 2, 0, 1, 1, 0}, math.MaxUint64), 1, 1)
		}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			bogus := *state
			tc.edit(&bogus)
			if err := bogus.CheckPacked(); err == nil {
				t.Fatal("wire validation accepted invalid numbered history")
			}
			if err := ApplyNumbered(e, &bogus, true); err == nil {
				t.Fatal("restore accepted invalid numbered history")
			}
			if e.Width() != 20 || e.Height() != 3 || e.ScrollbackLen() != last+1 {
				t.Fatal("rejected history changed the terminal dimensions or history length")
			}
			if wrapped, _ := e.ScrollbackSoftWrapped(last); !wrapped || !e.ScrollbackPadded(last) {
				t.Fatal("rejected history dropped the retained row's wrap or padding")
			}
		})
	}
}
