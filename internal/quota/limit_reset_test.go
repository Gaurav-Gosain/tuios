package quota

import (
	"testing"
	"time"
)

func TestLimitResetAt(t *testing.T) {
	at := time.Date(2026, 10, 30, 19, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		reset string
		want  time.Time
	}{
		{"7:20 PM", at.Add(20 * time.Minute)},
		{"12:15 AM", at.Add(5*time.Hour + 15*time.Minute)},
		{"Oct 30th, 2026 9:05 AM", time.Date(2026, 10, 30, 9, 5, 0, 0, time.UTC)},
		{"Oct 30 at 7:20 PM", at.Add(20 * time.Minute)},
		{"Jan 2 at 3:04 PM", time.Date(2027, 1, 2, 15, 4, 0, 0, time.UTC)},
		{"7:20pm (UTC)", at.Add(20 * time.Minute)},
		{"at some point", time.Time{}},
	} {
		if got := LimitResetAt(tc.reset, at); !got.Equal(tc.want) {
			t.Errorf("%q: got %v, want %v", tc.reset, got, tc.want)
		}
	}
}
