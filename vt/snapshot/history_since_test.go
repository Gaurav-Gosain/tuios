package snapshot

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func paneDump(e vt.Terminal) string {
	var b strings.Builder
	base, _ := e.ScrollbackBase()
	fmt.Fprintf(&b, "%dx%d base %d cursor %v\n", e.Width(), e.Height(), base, e.CursorPosition())
	for i := range e.ScrollbackLen() {
		wrapped, _ := e.ScrollbackSoftWrapped(i)
		fmt.Fprintf(&b, "%v %v %v\n", e.ScrollbackLine(i), wrapped, e.ScrollbackPadded(i))
	}
	for y := range e.Height() {
		for x := range e.Width() {
			fmt.Fprintf(&b, "%v|", e.CellAt(x, y))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestASnapshotSinceALineGivesTheSamePane: an emulator held a pane, missed
// output, clears and resizes, and asks for a snapshot. It must end as the same
// pane when it says where its history ends as when the snapshot carries every
// row, and the first snapshot must carry fewer rows.
func TestASnapshotSinceALineGivesTheSamePane(t *testing.T) {
	if _, ok := vt.NewWithScrollback(1, 1, 1).ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	rng := rand.New(rand.NewPCG(31, 32))
	sentAll, sentSince, since := 0, 0, 0
	for round := range 400 {
		w, h := 8+rng.IntN(30), 2+rng.IntN(8)
		limit, clientLimit := 20+rng.IntN(300), 20+rng.IntN(300)
		src := vt.NewWithScrollback(w, h, limit)
		seen := ""
		for range 1 + rng.IntN(5) {
			seen += randomPaneText(rng, false)
		}
		clients := [2]vt.Terminal{vt.NewWithScrollback(w, h, clientLimit), vt.NewWithScrollback(w, h, clientLimit)}
		_, _ = src.Write([]byte(seen))
		for _, c := range clients {
			_, _ = c.Write([]byte(seen))
			if err := Apply(c, Capture(src, w, h, 0, 0)); err != nil {
				t.Fatal(err)
			}
		}
		if rng.IntN(3) == 0 {
			w, h = 8+rng.IntN(30), 2+rng.IntN(8)
			src.Resize(w, h)
		}
		if rng.IntN(6) == 0 {
			_, _ = src.Write([]byte("\x1b[H\x1b[2J\x1b[3J"))
		}
		for range max(rng.IntN(8)-4, 0) {
			_, _ = src.Write([]byte(randomPaneText(rng, false)))
		}
		most := 0
		if rng.IntN(5) == 0 {
			most = 5 + rng.IntN(20)
		}
		base, _ := clients[1].ScrollbackBase()
		end := base + int64(clients[1].ScrollbackLen())
		for i, haveEnd := range []int64{0, end} {
			c := clients[i]
			state, finish := CapturePackedSince(src, w, h, most, c.ScrollbackLen(), haveEnd)
			finish()
			rows := packedRowCount(state.PackedScrollback)
			if i == 0 {
				sentAll += rows
			} else {
				sentSince += rows
			}
			c.Resize(w, h)
			if err := Apply(c, state); err != nil {
				t.Fatal(err)
			}
		}
		if got, want := paneDump(clients[1]), paneDump(clients[0]); got != want {
			t.Fatalf("round %d: the snapshot since line %d gives\n%s\nthe whole one gives\n%s", round, end, got, want)
		}
		if b, _ := src.ScrollbackBase(); b > 0 {
			since++
		}
	}
	if since < 100 || sentSince*3 > sentAll*2 {
		t.Fatalf("%d histories had dropped lines, %d rows were sent instead of %d", since, sentSince, sentAll)
	}
}

func TestASnapshotSinceAnUnknownLineIsWhole(t *testing.T) {
	src := vt.NewWithScrollback(20, 4, 50)
	base, ok := src.ScrollbackBase()
	if !ok {
		t.Skip("this backend does not number its history")
	}
	for i := range 200 {
		_, _ = fmt.Fprintf(src, "row %d\r\n", i)
	}
	base, _ = src.ScrollbackBase()
	for _, end := range []int64{0, -5, base, base - 10, base + 51, 1 << 60} {
		state, finish := CapturePackedSince(src, 20, 4, 0, 50, end)
		finish()
		if n := packedRowCount(state.PackedScrollback); n != 50 {
			t.Errorf("since line %d: %d rows, want all 50", end, n)
		}
	}
	state, finish := CapturePackedSince(src, 20, 4, 0, 50, base+50)
	finish()
	if n := packedRowCount(state.PackedScrollback); n != 4 {
		t.Errorf("a receiver that missed nothing gets %d rows, want the 4 of the overlap", n)
	}
}
