package main

import "testing"

func TestLogSizeRequiresWholeInput(t *testing.T) {
	for _, s := range []string{"1.5MiB", "4badKiB", "1048576junk", "17179869184GiB"} {
		if n, err := parseRecordSize(s); err == nil {
			t.Errorf("Accepted %q as %d bytes.", s, n)
		}
	}
	for s, want := range map[string]int64{"": 0, "4096": 4096, "010MiB": 10 << 20, "4 KiB": 4096, "1G": 1 << 30} {
		if n, err := parseRecordSize(s); err != nil || n != want {
			t.Errorf("For %q, got %d bytes and error %v. Expected %d bytes.", s, n, err, want)
		}
	}
}
