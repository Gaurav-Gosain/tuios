//go:build linux

package app

import (
	"math"
	"strings"
	"testing"
)

func TestParseMemInfoPercent(t *testing.T) {
	const sample = `MemTotal:       16000000 kB
MemFree:         2000000 kB
MemAvailable:    4000000 kB
Buffers:          500000 kB
Cached:          1500000 kB
`
	got, ok := parseMemInfoPercent(strings.NewReader(sample))
	if !ok {
		t.Fatal("parseMemInfoPercent returned ok=false")
	}
	if math.Abs(got-75) > 1e-6 {
		t.Fatalf("parseMemInfoPercent = %v, want 75", got)
	}

	const fallback = `MemTotal:       10000000 kB
MemFree:         1000000 kB
Buffers:          500000 kB
Cached:          1000000 kB
SReclaimable:     500000 kB
`
	got, ok = parseMemInfoPercent(strings.NewReader(fallback))
	if !ok {
		t.Fatal("fallback parseMemInfoPercent returned ok=false")
	}
	if math.Abs(got-70) > 1e-6 {
		t.Fatalf("fallback parseMemInfoPercent = %v, want 70", got)
	}
}
