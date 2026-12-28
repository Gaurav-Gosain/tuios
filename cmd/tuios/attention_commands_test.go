package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPrintAttentionListGroupsAndCleans(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	at := func(ago time.Duration) int64 { return now.Add(-ago).UnixNano() }
	raw, _ := json.Marshal(map[string]any{"items": []map[string]any{
		{"id": "3", "kind": "approval", "session": "fan-1", "name": "claude", "summary": "approve Bash: go test", "since": at(12 * time.Minute)},
		{"id": "4", "kind": "question", "session": "fan-2", "window": "0123456789abcdef", "summary": "which\x1b[31m branch?", "since": at(40 * time.Second)},
		{"id": "9", "kind": "mail", "session": "work", "name": "planner", "summary": "ready?", "count": 3, "since": at(3 * time.Hour)},
	}})
	var out bytes.Buffer
	if err := printAttentionList(&out, raw, now); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"Approvals\n   12m  #3     fan-1/claude  approve Bash: go test\n",
		"Questions\n   40s  #4     fan-2/01234567  which[31m branch?\n",
		"Mail\n    3h  #9     work/planner  ready? (3)\n",
		"3 need you, 0 to read.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\x1b") {
		t.Errorf("an escape reached the terminal: %q", got)
	}
}

func TestAttentionCountsKeepEveryRow(t *testing.T) {
	var out bytes.Buffer
	raw := json.RawMessage(`{"items":[{"kind":"approval","summary":"act"},{"kind":"finished","summary":"finished job"},{"kind":"question","stale":true,"summary":"offline"},{"kind":"approval","with_parent_until":1,"summary":"delegated"},{"kind":"question","snoozed_until":-1,"summary":"later"}]}`)
	if err := printAttentionList(&out, raw, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 needs you, 4 to read", "finished job", "offline", "delegated", "later"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
}

func TestQueueNoticeFallback(t *testing.T) {
	warnings := []attentionRow{{Session: "crew", Window: "a", Name: "same [a]", Summary: "The previous version may have sent a Codex prompt. Check the conversation before you send it again."}}
	raw, err := json.Marshal(map[string]any{"warnings": warnings})
	if err != nil {
		t.Fatal(err)
	}
	var queue, inbox bytes.Buffer
	if err := printAttentionList(&inbox, raw, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := printQueueRows(&queue, "crew", nil, warnings); err != nil {
		t.Fatal(err)
	}
	want := "crew/same [a]  " + warnings[0].Summary + "\n"
	t.Logf("queue ls and list-attention: %s", queue.String())
	if queue.String() != want || inbox.String() != want {
		t.Fatalf("queue=%q inbox=%q", queue.String(), inbox.String())
	}
}
