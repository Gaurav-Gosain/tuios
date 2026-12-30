package app

import (
	"math/rand"
	"testing"
)

func oldestByScan(sp *SixelPassthrough, ok func(uint32, *sixelEntry) bool) uint32 {
	var victim uint32
	for id, e := range sp.images {
		if ok(id, e) && (victim == 0 || e.seq < sp.images[victim].seq) {
			victim = id
		}
	}
	return victim
}

// TestOldestImageMatchesAScan adds, drops and evicts images at random and
// requires the eviction order to be the one a scan of every image gives. It
// also requires the order list to stay in step with the images held.
func TestOldestImageMatchesAScan(t *testing.T) {
	for seed := range 200 {
		rng := rand.New(rand.NewSource(int64(seed)))
		sp := NewSixelPassthroughWithOptions(SixelPassthroughOptions{Caps: &HostCapabilities{}})
		windows := []string{"a", "b", "c"}
		for step := range 600 {
			switch rng.Intn(5) {
			case 0, 1, 2:
				id := uint32(1 + rng.Intn(80))
				if sp.images[id] != nil {
					sp.dropLocked(id)
				}
				sp.frame.seq++
				sp.holdLocked(id, &sixelEntry{windowID: windows[rng.Intn(3)], bytes: 1, seq: sp.frame.seq})
			case 3:
				sp.dropLocked(uint32(1 + rng.Intn(80)))
			case 4:
				window, kept := windows[rng.Intn(3)], uint32(rng.Intn(4))
				ok := func(id uint32, e *sixelEntry) bool { return e.windowID == window && id%4 != kept }
				got, want := sp.oldestLocked(ok), oldestByScan(sp, ok)
				if got != want {
					t.Fatalf("seed %d step %d: oldest is %d, want %d", seed, step, got, want)
				}
				sp.dropLocked(got)
			}
			if len(sp.order) > 2*80+17 {
				t.Fatalf("seed %d step %d: %d turns kept for %d images", seed, step, len(sp.order), len(sp.images))
			}
		}
	}
}

func BenchmarkEvictAtTheImageCap(b *testing.B) {
	sp := NewSixelPassthroughWithOptions(SixelPassthroughOptions{Caps: &HostCapabilities{}})
	hold := func(id uint32) {
		sp.frame.seq++
		sp.holdLocked(id, &sixelEntry{windowID: "w", bytes: 1, seq: sp.frame.seq})
	}
	for i := range uint32(sixelMaxImages) {
		hold(i + 1)
	}
	next := uint32(sixelMaxImages)
	for b.Loop() {
		next++
		hold(next)
		sp.evictLocked("w", nil)
	}
}
