package tml

import (
	"slices"
	"strings"
	"time"
)

var clockLabels = []struct{ layout, unit string }{
	{"3 pm", "hour"}, {"3pm", "hour"}, {"3 PM", "hour"}, {"3PM", "hour"},
	{"3:04 pm", "hour"}, {"3:04pm", "hour"}, {"3:04 PM", "hour"}, {"3:04PM", "hour"}, {"15:04", "hour"},
	{"Mon", "day"}, {"Monday", "day"},
	{"2006-01-02", "day"}, {"2 Jan 2006", "day"}, {"2 January 2006", "day"}, {"Jan 2, 2006", "day"}, {"January 2, 2006", "day"},
	{"2 Jan", "day"}, {"2 January", "day"}, {"Jan 2", "day"}, {"January 2", "day"},
	{"Jan", "month"}, {"January", "month"}, {"Jan 2006", "month"}, {"January 2006", "month"}, {"2006-01", "month"},
}

// NowLabel reads labels as times that are all written in one way, such as
// 10 am, 14:00, Mon, 22 Dec or 2026-12-22, and returns the label of now
// written in the same way. unit is hour, day or month. ok is false when the
// labels are not times.
func NowLabel(labels []string, now time.Time) (label, unit string, ok bool) {
	l, unit, ok := clockLayout(labels)
	if !ok {
		return "", "", false
	}
	return nowIn(l, unit, now), unit, true
}

func nowIn(layout, unit string, now time.Time) string {
	if unit == "hour" {
		now = now.Add(-time.Duration(now.Minute()) * time.Minute)
	}
	return now.Format(layout)
}

func clockLayout(labels []string) (layout, unit string, ok bool) {
	if len(labels) == 0 {
		return "", "", false
	}
	for _, c := range clockLabels {
		if !slices.ContainsFunc(labels, func(s string) bool {
			t, err := time.Parse(c.layout, s)
			return err != nil || c.unit == "hour" && t.Minute() != 0 || !strings.EqualFold(t.Format(c.layout), s) && !weekday(c.layout)
		}) {
			return c.layout, c.unit, true
		}
	}
	return "", "", false
}

func weekday(layout string) bool { return strings.HasPrefix(layout, "Mon") }

// Tally adds by to the field value of the row whose field label is at, and
// returns the place of that row and the row after the change. An empty at is
// the row for now: the label that NowLabel gives. When no row has the label,
// the row is new and at is the place to insert it. ok is false when an empty
// at finds no times to go by.
func Tally(rows []any, label, value, at string, by float64, now time.Time) (i int, row map[string]any, found, ok bool) {
	labels := make([]string, len(rows))
	for k, r := range rows {
		m, _ := r.(map[string]any)
		labels[k] = Stringify(m[label])
	}
	i = len(rows)
	if at == "" {
		layout, unit, isTime := clockLayout(labels)
		if !isTime {
			return 0, nil, false, false
		}
		at = nowIn(layout, unit, now)
		if unit == "hour" {
			t, _ := time.Parse(layout, at)
			for k := len(labels) - 1; k >= 0; k-- {
				if was, _ := time.Parse(layout, labels[k]); was.After(t) {
					i = k
				}
			}
		}
	}
	row = map[string]any{label: at, value: by}
	for k, l := range labels {
		if !strings.EqualFold(l, at) {
			continue
		}
		m, _ := rows[k].(map[string]any)
		for f, v := range m {
			if f != value {
				row[f] = v
			}
		}
		if n, isNumber := m[value].(float64); isNumber {
			row[value] = n + by
		}
		return k, row, true, true
	}
	return i, row, false, true
}
