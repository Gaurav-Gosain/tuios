package sortx

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"testing"
)

type item struct {
	key int
	pos int
}

func items(n int, seed uint64) []item {
	r := rand.New(rand.NewPCG(seed, 1))
	out := make([]item, n)
	for i := range out {
		out[i] = item{key: r.IntN(n/2 + 1), pos: i}
	}
	return out
}

func byKey(a, b item) int { return cmp.Compare(a.key, b.key) }

// TestSameOrderAsSlices is the claim the cold paths rely on: switching a call
// from slices to sortx changes no output, not even the order of ties in the
// unstable sort. The sizes cross the insertion-sort and ninther thresholds of
// pdqsort and the block size of the stable sort.
func TestSameOrderAsSlices(t *testing.T) {
	for seed := range uint64(500) {
		for _, n := range []int{0, 1, 2, 3, 12, 13, 20, 40, 51, 200, 1500} {
			want, got := items(n, seed), items(n, seed)
			slices.SortFunc(want, byKey)
			SortFunc(got, byKey)
			if !slices.Equal(want, got) {
				t.Fatalf("SortFunc: seed %d, n %d: order differs from slices.SortFunc", seed, n)
			}

			want, got = items(n, seed), items(n, seed)
			slices.SortStableFunc(want, byKey)
			SortStableFunc(got, byKey)
			if !slices.Equal(want, got) {
				t.Fatalf("SortStableFunc: seed %d, n %d: order differs from slices.SortStableFunc", seed, n)
			}

			want, got = items(n, seed), items(n, seed)
			slices.SortStableFunc(want, byKey)
			ShortStableFunc(got, byKey)
			if !slices.Equal(want, got) {
				t.Fatalf("ShortStableFunc: seed %d, n %d: order differs from slices.SortStableFunc", seed, n)
			}
		}
	}
}

func TestDeleteFuncMatchesSlices(t *testing.T) {
	type box struct{ p *int }
	v1, v2, v3 := 1, 2, 3
	orig := []box{{&v1}, {&v2}, {&v3}}
	got := DeleteFunc(orig, func(b box) bool { return *b.p == 2 })
	if len(got) != 2 || *got[0].p != 1 || *got[1].p != 3 {
		t.Fatalf("DeleteFunc = %v", got)
	}
	if orig[2].p != nil {
		t.Fatalf("DeleteFunc did not clear trailing element")
	}
	for seed := range uint64(50) {
		for _, n := range []int{0, 1, 2, 5, 20} {
			a, b := items(n, seed), items(n, seed)
			want := slices.DeleteFunc(a, func(x item) bool { return x.key%2 == 0 })
			got := DeleteFunc(b, func(x item) bool { return x.key%2 == 0 })
			if !slices.Equal(want, got) {
				t.Fatalf("DeleteFunc mismatch seed=%d n=%d", seed, n)
			}
		}
	}
}

func TestInsertMatchesSlices(t *testing.T) {
	for _, n := range []int{0, 1, 4} {
		for i := 0; i <= n; i++ {
			for _, ins := range [][]int{nil, {99}, {98, 99, 100}} {
				a := make([]int, n)
				for k := range a {
					a[k] = k + 1
				}
				b := slices.Clone(a)
				want := slices.Insert(a, i, ins...)
				got := Insert(b, i, ins...)
				if !slices.Equal(want, got) {
					t.Fatalf("Insert(n=%d, i=%d, ins=%v) = %v, want %v", n, i, ins, got, want)
				}
			}
		}
	}
}
