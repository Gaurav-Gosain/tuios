package text

import (
	"slices"
	"sync"
	"testing"
)

func TestConcurrentLabelTags(t *testing.T) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			<-start
			label := LayoutLabel("<SPAN>X<sub>2</sub>y<sup>3</sup></SPAN><other>", false, MetricsMeasurer, 14, 1000, 0)
			if got := label.Plain(); !slices.Equal(got, []string{"X₂y³<other>"}) {
				t.Errorf("unexpected text %q", got)
			}
		})
	}
	close(start)
	wg.Wait()
}
