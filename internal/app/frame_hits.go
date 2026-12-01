package app

import "github.com/Gaurav-Gosain/tuios/internal/overlay"

type hitSurface uint8

const (
	hitRail hitSurface = iota
	hitRailSecondary
	hitMenu
	hitSurfaceCount
)

type frameHit struct {
	rect overlay.Rect
	z    int
	ref  int
}

type hitSlot struct {
	on   bool
	seq  int
	hits []frameHit
}

type frameHits struct {
	slots [hitSurfaceCount]hitSlot
	seq   int
}

func (f *frameHits) begin() {
	for i := range f.slots {
		f.slots[i].on = false
		f.slots[i].hits = f.slots[i].hits[:0]
	}
	f.seq = 0
}

func (f *frameHits) put(s hitSurface) *hitSlot {
	slot := &f.slots[s]
	if !slot.on {
		slot.on = true
		slot.seq = f.seq
		f.seq++
	}
	slot.hits = slot.hits[:0]
	return slot
}

func (s *hitSlot) add(r overlay.Rect, z, ref int) {
	s.hits = append(s.hits, frameHit{rect: r, z: z, ref: ref})
}

func above(z, seq, i int, best frameHit, bestSeq, bestI int, found bool) bool {
	if !found || z != best.z {
		return !found || z > best.z
	}
	if seq != bestSeq {
		return seq > bestSeq
	}
	return i > bestI
}

func (f *frameHits) at(x, y int) (hitSurface, frameHit, bool) {
	var (
		best           frameHit
		bestS          hitSurface
		bestSeq, bestI int
		found          bool
	)
	for s := range f.slots {
		slot := &f.slots[s]
		if !slot.on {
			continue
		}
		for i := range slot.hits {
			h := &slot.hits[i]
			if h.rect.Contains(x, y) && above(h.z, slot.seq, i, best, bestSeq, bestI, found) {
				best, bestS, bestSeq, bestI, found = *h, hitSurface(s), slot.seq, i, true
			}
		}
	}
	return bestS, best, found
}

func (f *frameHits) in(s hitSurface, x, y int) (frameHit, bool) {
	slot := &f.slots[s]
	var best frameHit
	bestI, found := 0, false
	for i := range slot.hits {
		h := &slot.hits[i]
		if h.rect.Contains(x, y) && above(h.z, 0, i, best, 0, bestI, found) {
			best, bestI, found = *h, i, true
		}
	}
	return best, found
}

func (f *frameHits) rect(s hitSurface, ref int) (overlay.Rect, bool) {
	for _, h := range f.slots[s].hits {
		if h.ref == ref {
			return h.rect, true
		}
	}
	return overlay.Rect{}, false
}
