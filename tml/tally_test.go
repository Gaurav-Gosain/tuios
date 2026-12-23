package tml

import (
	"testing"
	"time"
)

func TestNowLabel(t *testing.T) {
	now := time.Date(2026, 12, 22, 14, 37, 0, 0, time.UTC)
	for _, c := range []struct {
		labels      []string
		label, unit string
	}{
		{[]string{"10 am", "11 am", "2 pm"}, "2 pm", "hour"},
		{[]string{"9AM", "10AM"}, "2PM", "hour"},
		{[]string{"08:00", "09:00"}, "14:00", "hour"},
		{[]string{"Mon", "Tue"}, "Tue", "day"},
		{[]string{"Monday", "Friday"}, "Tuesday", "day"},
		{[]string{"21 Dec", "1 Jan"}, "22 Dec", "day"},
		{[]string{"2026-12-01"}, "2026-12-22", "day"},
		{[]string{"Jan", "May"}, "Dec", "month"},
		{[]string{"May"}, "Dec", "month"},
		{[]string{"Latte", "Mocha"}, "", ""},
		{[]string{"08:15", "09:00"}, "", ""},
		{[]string{"Mon", ""}, "", ""},
		{nil, "", ""},
	} {
		label, unit, ok := NowLabel(c.labels, now)
		if label != c.label || unit != c.unit || ok != (c.unit != "") {
			t.Errorf("%q gives %q, %q, %v", c.labels, label, unit, ok)
		}
	}
}

func TestTally(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 5, 0, 0, time.UTC)
	rows := []any{
		map[string]any{"time": "8 am", "cups": 2.0},
		map[string]any{"time": "10 am", "cups": 4.0, "role": "error"},
	}
	i, row, found, ok := Tally(rows, "time", "cups", "", 1, now)
	if i != 1 || found || !ok || row["time"] != "9 am" || row["cups"] != 1.0 {
		t.Fatal(i, row, found, ok)
	}
	i, row, found, ok = Tally(rows, "time", "cups", "10 AM", -1, now)
	if i != 1 || !found || !ok || row["time"] != "10 am" || row["cups"] != 3.0 || row["role"] != "error" {
		t.Fatal(i, row, found, ok)
	}
	if _, _, _, ok = Tally([]any{map[string]any{"time": "tea"}}, "time", "cups", "", 1, now); ok {
		t.Fatal("a chart of drinks has no row for now")
	}
}
