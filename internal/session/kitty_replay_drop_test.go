package session

import (
	"math/rand"
	"slices"
	"testing"

	"tuios.dev/vt"
)

func resetKittyReplayLogs(t testing.TB) {
	t.Cleanup(func() {
		kittyReplayLogs.mu.Lock()
		kittyReplayLogs.logs, kittyReplayLogs.bytes = nil, 0
		kittyReplayLogs.mu.Unlock()
	})
}

// TestDropKeepsTheSameEntries drops random entries from logs of every size
// and requires the entries, the byte count and the sixel count that a plain
// delete leaves, with no body left behind in the freed part of the list.
func TestDropKeepsTheSameEntries(t *testing.T) {
	resetKittyReplayLogs(t)
	for seed := range 400 {
		rng := rand.New(rand.NewSource(int64(seed)))
		var l kittyReplayLog
		var want []uint64
		for range 40 {
			for range rng.Intn(60) {
				e := kittyReplayEntry{Body: make([]byte, 1+rng.Intn(50)), Row: int64(rng.Intn(30)), Sixel: uint32(rng.Intn(2))}
				if e.Sixel != 0 {
					l.sixels++
				}
				l.add(e, nil, true)
				want = append(want, l.Entries[len(l.Entries)-1].seq)
			}
			before := l.Entries
			row, prefix := int64(rng.Intn(30)), uint64(0)
			if len(want) > 0 && rng.Intn(2) == 0 {
				prefix = want[rng.Intn(len(want))]
			}
			match := func(e *kittyReplayEntry) bool { return e.seq < prefix || e.Row == row }
			var kept []uint64
			for i := range l.Entries {
				if !match(&l.Entries[i]) {
					kept = append(kept, l.Entries[i].seq)
				}
			}
			l.drop(match)
			want = kept
			var got []uint64
			bytes, sixels, live := 0, 0, 0
			for i := range l.Entries {
				got = append(got, l.Entries[i].seq)
				bytes += len(l.Entries[i].Body)
				if l.Entries[i].Sixel != 0 {
					sixels++
				}
			}
			for i := range before {
				if before[i].Body != nil {
					live++
				}
			}
			if !slices.Equal(got, want) || bytes != l.bytes || sixels != l.sixels || live != len(l.Entries) {
				t.Fatalf("seed %d: kept %v, want %v; %d bytes, counted %d; %d sixels, counted %d; %d bodies held for %d entries",
					seed, got, want, bytes, l.bytes, sixels, l.sixels, live, len(l.Entries))
			}
		}
		l.close()
	}
}

// TestSixelIDSkipsTheOnesInUse wraps the id counter onto images the log still
// keeps.
func TestSixelIDSkipsTheOnesInUse(t *testing.T) {
	resetKittyReplayLogs(t)
	var l kittyReplayLog
	defer l.close()
	for _, id := range []uint32{1, 2, 4, vt.SixelMaxID} {
		l.add(kittyReplayEntry{Body: []byte("x"), Sixel: id}, nil, true)
	}
	l.SixelID = vt.SixelMaxID - 1
	var got []uint32
	for range 3 {
		id := l.nextSixelID()
		l.add(kittyReplayEntry{Body: []byte("x"), Sixel: id}, nil, true)
		got = append(got, id)
	}
	if want := []uint32{3, 5, 6}; !slices.Equal(got, want) {
		t.Fatalf("ids %v, want %v", got, want)
	}
}

func BenchmarkSixelInAFullHistory(b *testing.B) {
	resetKittyReplayLogs(b)
	var l kittyReplayLog
	defer l.close()
	cmd := &vt.SixelCommand{RawSequence: []byte("q#0;2;100;0;0#0!40~")}
	const rows = 10000
	for i := range int64(rows) {
		l.noteSixel(cmd, kittyReplayPos{row: i})
	}
	b.ReportAllocs()
	row := int64(rows)
	for b.Loop() {
		l.noteSixel(cmd, kittyReplayPos{row: row, first: row - rows})
		row++
	}
}
