package vt

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
)

func TestScrollbackLazyGramMaskSearchRace(t *testing.T) {
	e := NewEmulator(60, 10)
	e.SetScrollbackMaxLines(2048)
	var buf bytes.Buffer
	for i := range 1500 {
		if i == 300 {
			buf.WriteString("needle-alpha-unique\r\n")
		} else if i == 1100 {
			buf.WriteString("NEEDLE-BETA-UPPER\r\n")
		} else {
			fmt.Fprintf(&buf, "filler-row-%05d-abcdefgh\r\n", i)
		}
	}
	_, _ = e.Write(buf.Bytes())

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 10 {
				var hits []int
				query := "needle-alpha"
				cs := id%2 == 0
				if id%3 == 0 {
					query = "needle-beta"
					cs = false
				}
				e.SearchScrollback(0, e.ScrollbackLen(), query, cs, func(line, _, _ int) bool {
					hits = append(hits, line)
					return true
				})
				if len(hits) != 1 {
					t.Errorf("goroutine %d query %q got %d hits, want 1", id, query, len(hits))
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
