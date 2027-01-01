package snapshot

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"tuios.dev/vt"
)

func TestApplyPackedHistoryMatchesUnpacked(t *testing.T) {
	rng := rand.New(rand.NewPCG(91, 92))
	for round := range 80 {
		w, h := 6+rng.IntN(60), 2+rng.IntN(14)
		src := vt.NewWithScrollback(w, h, 400)
		_, _ = src.Write([]byte(randomPaneText(rng, round%3 == 0)))
		if round%4 == 0 {
			_, _ = src.Write([]byte("\x1b[38;2;200;50;80m世界🎉e\u0301\x1b]8;;https://example.com\x07link\x1b]8;;\x07\x1b[0m\r\n"))
		}
		if round%5 == 0 {
			src.Resize(max(w/2, 4), h)
		}
		lines := src.ScrollbackLen()
		for _, keep := range []int{0, lines / 2, lines} {
			stPacked := CaptureHistory(src, 400).State(keep)
			stUnpacked := cloneBenchState(stPacked)
			if err := stUnpacked.Unpack(); err != nil {
				t.Fatalf("round %d unpack: %v", round, err)
			}
			dstPacked := vt.NewWithScrollback(stPacked.Width, stPacked.Height, 1000)
			dstUnpacked := vt.NewWithScrollback(stUnpacked.Width, stUnpacked.Height, 1000)
			if err := ApplyHistory(dstPacked, stPacked); err != nil {
				t.Fatalf("round %d packed apply: %v", round, err)
			}
			if err := ApplyHistory(dstUnpacked, stUnpacked); err != nil {
				t.Fatalf("round %d unpacked apply: %v", round, err)
			}
			if dstPacked.ScrollbackLen() != dstUnpacked.ScrollbackLen() {
				t.Fatalf("round %d scrollback len %d, want %d", round, dstPacked.ScrollbackLen(), dstUnpacked.ScrollbackLen())
			}
			if dstPacked.CursorPosition() != dstUnpacked.CursorPosition() {
				t.Fatalf("round %d cursor %v, want %v", round, dstPacked.CursorPosition(), dstUnpacked.CursorPosition())
			}
			gotBase, gotOK := dstPacked.ScrollbackBase()
			wantBase, wantOK := dstUnpacked.ScrollbackBase()
			if gotBase != wantBase || gotOK != wantOK {
				t.Fatalf("round %d base (%d,%v), want (%d,%v)", round, gotBase, gotOK, wantBase, wantOK)
			}
			for i := range dstPacked.ScrollbackLen() {
				if err := diffWireRow(historyWireRow(dstPacked, i), historyWireRow(dstUnpacked, i)); err != nil {
					t.Fatalf("round %d scrollback row %d: %v", round, i, err)
				}
			}
			for y := range dstPacked.Height() {
				if err := diffWireRow(mainWireRow(dstPacked, y), mainWireRow(dstUnpacked, y)); err != nil {
					t.Fatalf("round %d main row %d: %v", round, y, err)
				}
			}
			if !reflect.DeepEqual(dstPacked.Render(), dstUnpacked.Render()) {
				t.Fatalf("round %d render differs", round)
			}
			_ = dstPacked.Close()
			_ = dstUnpacked.Close()
		}
		_ = src.Close()
	}

	bad := &State{
		Width:            10,
		Height:           5,
		Styles:           []StyleState{{}},
		PackedScrollback: []byte{1, 10, 11},
	}
	dst := vt.New(10, 5)
	if err := ApplyHistory(dst, bad); err == nil {
		t.Fatal("malformed packed scrollback should fail ApplyHistory")
	}
	_ = dst.Close()
}

func buildBenchHistory(tb testing.TB, cols, rows, lines int) *State {
	tb.Helper()
	src := vt.NewWithScrollback(cols, rows, lines+rows)
	for i := range lines + rows {
		fmt.Fprintf(src, "\x1b[38;5;%d;48;5;%dm[%05d] func handleRequest(ctx context.Context, id uint64) error { return process(%d, %d) }\x1b[0m\r\n",
			16+(i%216), 232+(i%24), i, i*3, i*7)
	}
	st := CaptureHistory(src, lines).State(lines)
	_ = src.Close()
	return st
}

func cloneBenchState(st *State) *State {
	cp := *st
	if st.Styles != nil {
		cp.Styles = append([]StyleState(nil), st.Styles...)
	}
	if st.PackedScreen != nil {
		cp.PackedScreen = append([]byte(nil), st.PackedScreen...)
	}
	if st.PackedScrollback != nil {
		cp.PackedScrollback = append([]byte(nil), st.PackedScrollback...)
	}
	if st.PackedMain != nil {
		cp.PackedMain = append([]byte(nil), st.PackedMain...)
	}
	return &cp
}

func BenchmarkApplyHistory(b *testing.B) {
	template := buildBenchHistory(b, 200, 55, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		b.StopTimer()
		st := cloneBenchState(template)
		dst := vt.NewWithScrollback(st.Width, st.Height, 10000)
		b.StartTimer()
		if err := ApplyHistory(dst, st); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		_ = dst.Close()
		b.StartTimer()
	}
}
