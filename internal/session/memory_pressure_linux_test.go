package session

import (
	"bytes"
	"os"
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

func TestPressureTriggerAndRecovery(t *testing.T) {
	var buf bytes.Buffer
	if err := writePressureTrigger(&buf, "some 20000 2000000"); err != nil || buf.String() != "some 20000 2000000\x00" {
		t.Fatal(buf.Bytes(), err)
	}
	var p psiEpisode
	now := time.Now()
	low := false
	notify := func(v bool) { low = v }
	p.event(now, true, notify)
	if !low || p.timeout(now) != 30000 {
		t.Fatal(low, p.timeout(now))
	}
	p.recover(now.Add(30*time.Second), notify)
	if low || p.timeout(now) != -1 {
		t.Fatal("warning survived the quiet interval")
	}
}

func TestPressureFallbackMemory(t *testing.T) {
	setMemory(t, 24<<20, 1<<30)
	if m, ok := readMemory(); !ok || !m.low() {
		t.Fatal(m, ok)
	}
	if err := os.WriteFile(os.Getenv("TUIOS_MEMINFO"), []byte("MemTotal: 1024 kB\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readMemory(); ok {
		t.Fatal("missing available memory read as zero")
	}
}
