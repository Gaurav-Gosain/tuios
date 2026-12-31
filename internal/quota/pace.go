package quota

import (
	"strings"
	"time"
)

func claudeReset(s string, at time.Time) string {
	clock, suffix, zoned := strings.Cut(s, "(")
	if !zoned {
		return clock
	}
	zone, _, ok := strings.Cut(suffix, ")")
	if !ok || zone == "" {
		return ""
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return ""
	}
	reset := resetTime(strings.TrimSpace(clock), at.In(loc))
	if reset.IsZero() {
		return ""
	}
	return reset.Format(time.RFC3339)
}

func resetTime(s string, at time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	for _, layout := range []string{"3pm", "3:04pm", "15:04", "Jan 2, 3pm", "Jan 2, 3:04pm", "Jan 2 15:04", "Jan 2, 15:04"} {
		t, err := time.ParseInLocation(layout, strings.ToLower(s), at.Location())
		if err != nil {
			continue
		}
		if strings.HasPrefix(layout, "Jan") {
			t = t.AddDate(at.Year(), 0, 0)
			if t.Before(at) {
				t = t.AddDate(1, 0, 0)
			}
		} else {
			t = time.Date(at.Year(), at.Month(), at.Day(), t.Hour(), t.Minute(), 0, 0, at.Location())
			if t.Before(at) {
				t = t.AddDate(0, 0, 1)
			}
		}
		return t
	}
	return time.Time{}
}

func weekday(s string) time.Weekday {
	for day := time.Sunday; day <= time.Saturday; day++ {
		if day.String() == s {
			return day
		}
	}
	return -1
}

func (w *Window) expired(at, now time.Time) bool {
	if w.Reset == "" {
		return false
	}
	reset := resetTime(w.Reset, at)
	if reset.IsZero() {
		day := weekday(w.Reset)
		if day < 0 {
			return false
		}
		days := int(day-at.Weekday()+7) % 7
		reset = time.Date(at.Year(), at.Month(), at.Day()+days+1, 0, 0, 0, 0, at.Location())
	}
	return !now.Before(reset)
}

func (w *Window) forecast(at time.Time) {
	reset := resetTime(w.Reset, at)
	if reset.IsZero() || reset.Before(at) || w.Minutes <= 0 || w.Minutes > 10080 {
		return
	}
	elapsed := at.Sub(reset.Add(-time.Duration(w.Minutes) * time.Minute))
	if elapsed <= 0 {
		return
	}
	until := reset
	if w.Used > 0 {
		left := float64(elapsed) * (100 - w.Used) / w.Used
		if left < float64(reset.Sub(at)) {
			until = at.Add(time.Duration(left))
		}
	}
	w.LastsUntil = until.UTC().Format(time.RFC3339)
}

// LimitResetAt resolves a local reset clock against the time the agent reported the limit.
func LimitResetAt(reset string, reported time.Time) time.Time {
	if strings.Contains(reset, "(") {
		reset = claudeReset(reset, reported)
	}
	if fields := strings.Fields(reset); len(fields) == 5 {
		fields[1] = strings.TrimRight(strings.TrimSuffix(fields[1], ","), "stndrh")
		if t, err := time.ParseInLocation("Jan 2 2006 3:04 PM", strings.Join(fields, " "), reported.Location()); err == nil {
			return t
		}
	}
	reset = strings.NewReplacer(" PM", "pm", " AM", "am", " at ", ", ").Replace(reset)
	return resetTime(reset, reported)
}
