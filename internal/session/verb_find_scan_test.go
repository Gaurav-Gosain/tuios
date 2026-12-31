package session

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

// TestScanReadsEveryHistoryRow: a pattern search reads the rows that the
// cells of the history show, from the newest to the oldest, it stops at the
// first row that is enough, and it reads no history when no time is left.
func TestScanReadsEveryHistoryRow(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	parts := []string{
		"word", " ", "   ", "界", "é", "\x1b[31m", "\x1b[44m", "\x1b[m", "\r\n", "\r\n\r\n", "\t", "\x1b[12C", strings.Repeat("long ", 13),
		vt.SixelMarkerLead, "end\r\n",
	}
	for range 200 {
		em := vt.NewEmulator(40, 6)
		for range r.IntN(1500) {
			_, _ = em.Write([]byte(parts[r.IntN(len(parts))]))
		}
		stop := -1
		if r.IntN(2) == 0 {
			stop = r.IntN(400)
		}
		last := em.ScrollbackLen() + em.Height()
		next, history := last-1, 0
		bottom, complete := (&PTY{terminal: em}).scanLines(time.Now().Add(time.Minute), func(row int, line string) bool {
			if row != next {
				t.Fatalf("row %d came when row %d is next", row, next)
			}
			if row < em.ScrollbackLen() {
				history++
				if want := searchRowText(em.ScrollbackLine(row)); line != want {
					t.Fatalf("row %d is %q, want %q", row, line, want)
				}
			}
			next--
			return last-1-next != stop
		})
		if !complete || bottom != last-1 {
			t.Fatalf("the scan of %d rows starts at %d, complete %v", last, bottom, complete)
		}
		if want := max(0, em.ScrollbackLen()-max(0, last-stop)); stop > 0 && history != want || stop <= 0 && next != -1 {
			t.Fatalf("the scan of %d rows that stops after %d read %d history rows, want %d", last, stop, history, want)
		}
	}
	em := vt.NewEmulator(40, 6)
	_, _ = em.Write([]byte(strings.Repeat("a\r\n", 600)))
	n := 0
	if _, complete := (&PTY{terminal: em}).scanLines(time.Now().Add(-time.Second), func(int, string) bool { n++; return true }); complete || n != em.Height() {
		t.Fatalf("a scan with no time left reads %d rows, complete %v", n, complete)
	}
}
