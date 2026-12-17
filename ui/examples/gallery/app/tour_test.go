package app

import (
	"fmt"
	"testing"
)

// TestTourSmallSizes draws every page at the small sizes a phone or a
// narrow terminal gives. A page must not panic at any of them.
func TestTourSmallSizes(t *testing.T) {
	for w := 20; w <= 100; w += 5 {
		for h := 8; h <= 30; h += 2 {
			t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
				m := New(w, h)
				for i := range pages {
					func() {
						defer func() {
							if p := recover(); p != nil {
								t.Errorf("page %s at %dx%d: %v", pages[i].Name, w, h, p)
							}
						}()
						m.Show(i, 0, 0)
						f := m.Frame()
						f.Begin(ShotTime)
						m.Draw(f)
						f.End()
					}()
				}
			})
		}
	}
}
