package main

import (
	"testing"
	"time"
)

func TestRecordLimitBelowOneMillisecond(t *testing.T) {
	for duration, want := range map[time.Duration]int64{0: 0, time.Nanosecond: 1, 500 * time.Microsecond: 1, time.Millisecond: 1, time.Second: 1000} {
		params := map[string]any{}
		setRecordDuration(params, duration)
		if got, ok := params["duration_ms"].(int64); got != want || ok != (duration > 0) {
			t.Errorf("duration %v gives %v. Expected %d milliseconds for a positive limit.", duration, params, want)
		}
	}
}
