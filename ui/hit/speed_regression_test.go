package hit

import (
	"sync"
	"testing"

	"tuios.dev/cell"
)

// TestReviewHitMapConcurrentAtCovered checks that concurrent read queries
// (At and Covered) on a finished hit.Map do not data-race.
func TestReviewHitMapConcurrentAtCovered(t *testing.T) {
	var m Map
	m.Begin(80, 24)
	for i := range 32 {
		m.Add(Region{
			ID:   ID(i + 1),
			Rect: cell.Rect{X: (i % 8) * 10, Y: (i / 8) * 5, W: 8, H: 4},
			Kind: Button,
		})
	}

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(off int) {
			defer wg.Done()
			for i := range 100 {
				x := (i*7 + off) % 80
				y := (i*3 + off) % 24
				_, _ = m.At(x, y)
				_ = m.Covered(x, y)
			}
		}(g)
	}
	wg.Wait()
}

// TestHitMapConcurrentWithScope checks that concurrent reads respect a modal
// Scope region without data races.
func TestHitMapConcurrentWithScope(t *testing.T) {
	var m Map
	m.Begin(40, 20)
	m.Add(Region{ID: 1, Rect: cell.Rect{X: 0, Y: 0, W: 40, H: 20}, Kind: Area})
	m.Trap(2)
	m.Add(Region{ID: 3, Rect: cell.Rect{X: 10, Y: 5, W: 10, H: 5}, Kind: Button})

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				if _, ok := m.At(2, 2); ok {
					t.Errorf("At(2,2) matched outside modal scope")
					return
				}
				if m.Covered(2, 2) {
					t.Errorf("Covered(2,2) true outside modal scope")
					return
				}
				if r, ok := m.At(12, 7); !ok || r.ID != 3 {
					t.Errorf("At(12,7) = (%+v, %v), want ID 3", r, ok)
					return
				}
				if !m.Covered(12, 7) {
					t.Errorf("Covered(12,7) = false, want true")
					return
				}
			}
		}()
	}
	wg.Wait()
}
