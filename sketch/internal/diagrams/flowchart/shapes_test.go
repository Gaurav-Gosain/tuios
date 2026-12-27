package flowchart

import (
	"sync"
	"testing"
)

func TestShapeLookups(t *testing.T) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			<-start
			if i%2 == 0 {
				if !IsValidShape("framed-rectangle") {
					t.Error("missing framed-rectangle")
				}
			} else if got := CanonicalShape("framed-rectangle"); got != "fr-rect" {
				t.Errorf("framed-rectangle maps to %q", got)
			}
		})
	}
	close(start)
	wg.Wait()
	for _, group := range SHAPES {
		for _, name := range group {
			if got := CanonicalShape(name); !IsValidShape(name) || got != group[0] {
				t.Errorf("shape %q maps to %q, want %q", name, got, group[0])
			}
		}
	}
	for _, name := range INTERNAL {
		if !IsValidShape(name) || CanonicalShape(name) != name {
			t.Errorf("missing internal shape %q", name)
		}
	}
	for name, want := range SYNTAX {
		if got := CanonicalShape(name); got != want {
			t.Errorf("syntax %q maps to %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"", "unknown"} {
		if IsValidShape(name) || CanonicalShape(name) != "rect" {
			t.Errorf("unexpected fallback for %q", name)
		}
	}
}
