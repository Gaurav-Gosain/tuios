package input

import (
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

type countedPages struct {
	mu                     sync.Mutex
	daemon                 vt.Terminal
	wait, later            time.Duration
	quick, short, failAt   int
	now, most, asked, last int
}

func (c *countedPages) read(before int64, limit int) (*snapshot.HistoryPage, error) {
	c.mu.Lock()
	c.now++
	c.asked++
	c.most, c.last = max(c.most, c.now), c.now
	n, wait := c.asked, c.wait
	if c.later > 0 && n > c.quick {
		wait = c.later
	}
	c.mu.Unlock()
	<-time.After(wait)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now--
	if n == c.failAt {
		return nil, errors.New("no answer")
	}
	if c.short > 0 && n%c.short == 0 && limit > 100 {
		before, limit = before-77, limit-77
	}
	page, finish := snapshot.CaptureHistoryPage(c.daemon, before, limit)
	finish()
	return page, nil
}

func (c *countedPages) copyLines(t *testing.T, from, count int) (string, time.Duration, error) {
	t.Helper()
	_, w := paneOnDaemon(t, c.daemon, 100, c.read)
	selectLines(w, from, from+count-1)
	_, read := windowSelection(w)
	if read == nil {
		t.Fatal("the selection needs no read")
	}
	began := time.Now()
	text, err := read.Text(t.Context())
	return text, time.Since(began), err
}

// TestACopyAsksForPagesAhead copies over a slow link.
//
// The ways this can fail, written down first:
//   - the pages come back in another order, or one is missing or twice
//   - a page that is shorter than asked leaves a hole
//   - the copy waits for each page before it asks for the next
//   - a link that answers slowly gets many pages in one go
//   - a page that fails is passed over
func TestACopyAsksForPagesAhead(t *testing.T) {
	const lines = 60000
	d := newDaemonPane(t, lines, lines)
	run := func(name string, c *countedPages, fn func(t *testing.T, c *countedPages)) {
		t.Run(name, func(t *testing.T) {
			c.daemon = d
			synctest.Test(t, func(t *testing.T) { fn(t, c) })
		})
	}
	r := rand.New(rand.NewPCG(5, 2))
	for range 12 {
		from := r.IntN(lines - 1000)
		count := 1 + r.IntN(lines-500-from)
		run("any part", &countedPages{wait: time.Duration(r.IntN(200)) * time.Millisecond, short: r.IntN(5)}, func(t *testing.T, c *countedPages) {
			got, _, err := c.copyLines(t, from, count)
			if err != nil || got != copiedLines(from, from+count) {
				t.Errorf("lines %d to %d: %d bytes, %v", from, from+count, len(got), err)
			}
		})
	}
	run("a slow link", &countedPages{wait: 50 * time.Millisecond}, func(t *testing.T, c *countedPages) {
		if _, took, err := c.copyLines(t, 0, 50000); err != nil || took > 400*time.Millisecond {
			t.Errorf("49 pages took %v, %v", took, err)
		}
		if c.most != 32 {
			t.Errorf("%d pages were asked together, want 32", c.most)
		}
	})
	run("a very slow link", &countedPages{wait: 2 * time.Second}, func(t *testing.T, c *countedPages) {
		if _, _, err := c.copyLines(t, 0, 20000); err != nil || c.most != 1 {
			t.Errorf("%d pages were asked together, want 1, %v", c.most, err)
		}
	})
	run("a link that gets slow", &countedPages{wait: 10 * time.Millisecond, quick: 9, later: 2 * time.Second}, func(t *testing.T, c *countedPages) {
		if _, _, err := c.copyLines(t, 0, 50000); err != nil || c.last != 1 {
			t.Errorf("the last page was asked beside %d others, %v", c.last-1, err)
		}
	})
	run("a page that fails", &countedPages{wait: 50 * time.Millisecond, failAt: 9}, func(t *testing.T, c *countedPages) {
		if got, _, err := c.copyLines(t, 0, 50000); err == nil || got != "" {
			t.Errorf("the copy gave %d bytes and %v", len(got), err)
		}
		synctest.Wait()
		<-time.After(time.Second)
	})
}
