//go:build linux

package atspi

import (
	"testing"
	"time"
)

// TestSpeakerCountsAFlood: a short batch is spoken word for word at once.
// Output inside the gap waits, and a flood is spoken as a count. Negative
// control: drop the count branch from flush.
func TestSpeakerCountsAFlood(t *testing.T) {
	var s speaker
	now := time.Unix(100, 0)
	if say, _ := s.add(now, []string{"hello two"}, 0); say != "hello two" {
		t.Fatalf("one line says %q", say)
	}
	say, wait := s.add(now.Add(100*time.Millisecond), []string{"a", "b", "c", "d"}, 36)
	if say != "" || wait != outputGap-100*time.Millisecond {
		t.Fatalf("inside the gap: say %q, wait %v", say, wait)
	}
	if say := s.flush(now.Add(outputGap)); say != "40 new lines" {
		t.Fatalf("the flood says %q", say)
	}
	if say := s.flush(now.Add(2 * outputGap)); say != "" {
		t.Fatalf("an empty flush says %q", say)
	}
}
