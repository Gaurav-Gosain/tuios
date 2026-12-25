package session

import (
	"strings"
	"testing"
)

func TestMemoryPressure(t *testing.T) {
	a, events := recordingAttention()
	rows := []usageRow{{Window: "a", RSS: 1400 << 10}, {Window: "b", RSS: 3 << 30}, {Window: "c", RSS: 2 << 30}, {Window: "d", RSS: 1 << 30}}
	labels := map[string]string{"a": "small", "b": "build", "c": "review", "d": "tests"}
	active := false
	reads := 0
	send := pressureHandler(a, func() string {
		if !active {
			return ""
		}
		reads++
		return memoryMessage(rows, labels)
	})
	send(true)
	if len(*events) != 0 {
		t.Fatal("notice without agents")
	}
	active = true
	send(true)
	send(true)
	items := openItems(t, a)
	if len(items) != 1 || reads != 1 || len(*events) != 1 {
		t.Fatal(items, reads)
	}
	if items[0].Kind != AttentionNotice || strings.Contains(items[0].Summary, "small") || !strings.Contains(items[0].Summary, "build (3 GiB), review (2 GiB), tests (1 GiB)") || rows[0].Window != "a" {
		t.Fatal(items, rows)
	}
	a.dismiss(items[0].ID)
	send(true)
	if len(openItems(t, a)) != 0 || reads != 1 {
		t.Fatal("dismissed warning returned before recovery")
	}
	send(false)
	if len(openItems(t, a)) != 0 {
		t.Fatal("notice after recovery")
	}
	send(true)
	if len(openItems(t, a)) != 1 || reads != 2 {
		t.Fatal("missing second alert")
	}
	send(false)
	if len(openItems(t, a)) != 0 {
		t.Fatal("recovery left an alert open")
	}
	rows = rows[:1]
	send(true)
	if items = openItems(t, a); len(items) != 0 {
		t.Fatal("a notice about panes that use little: ", items)
	}
}
