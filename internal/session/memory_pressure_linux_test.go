package session

import (
	"testing"
	"time"
)

func TestMemoryPressurePSI(t *testing.T) {
	a, _ := recordingAttention()
	reads := 0
	notify := pressureHandler(a, func() string { reads++; return "Memory is low." })
	var episode psiEpisode
	now := time.Now()
	episode.event(now, true, notify)
	episode.event(now.Add(20*time.Second), false, notify)
	episode.event(now.Add(40*time.Second), true, notify)
	if reads != 1 {
		t.Fatal("pressure continued between warnings")
	}
	episode.event(now.Add(71*time.Second), true, notify)
	if reads != 2 {
		t.Fatal("missing alert after a quiet interval")
	}
}
