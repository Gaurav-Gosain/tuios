package quota

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQuota(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("PATH", home)
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "22")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "claude"), `#!/bin/sh
[ "$*" = "-p /usage --strict-mcp-config" ] || exit 1
echo run >> calls
echo 'Current session: 0% used, resets 4pm (Asia/Dubai)'
echo 'Current week (all models): 20% used, resets Dec 23, 12pm (Asia/Dubai)'
`)
	write(filepath.Join(home, "agy"), `#!/bin/sh
[ "$*" = "usage" ] || exit 1
printf 'Gemini\tWeekly\t99%%\tMonday\nGemini\t5 hours\t96%%\t3pm\nOther\tWeekly\t100%%\tTuesday\n'
`)
	stamp := time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339)
	path := filepath.Join(dir, "rollout.jsonl")
	write(path, `{"timestamp":"`+stamp+`","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":3,"window_minutes":10080,"resets_at":1800000000}}}}
{"payload":{"rate_limits":null}}
{`)
	var c Cache
	if rows, next := c.Read(t.Context(), nil); len(rows) != 0 || !next.IsZero() {
		t.Fatal("idle read")
	}
	rows, next := c.Read(t.Context(), map[string]bool{"claude-code": true, "codex": true, "antigravity": true})
	if len(rows) != 4 || next.IsZero() {
		t.Fatalf("%+v", rows)
	}
	if got := rows[0].Text(time.Now()); !strings.Contains(got, "20% of the week used, resets Dec 23, 12pm  0% of 5h used, resets 4pm") {
		t.Fatal(got)
	}
	if r := rows[1]; r.Week == nil || r.Short != nil || r.Week.Reset == "" || r.Age < 120 {
		t.Fatal(r)
	}
	if r := rows[2]; r.Week.Used != 1 || r.Short.Used != 4 || r.Week.Reset != "Monday" {
		t.Fatal(r)
	}
	if r := rows[3]; r.Week.Used != 0 || r.Short != nil {
		t.Fatal(r)
	}
	c.entries[0].last = time.Now().Add(-9 * time.Minute)
	if _, next := c.Read(t.Context(), map[string]bool{"claude-code": true, "codex": true}); !next.Equal(c.entries[0].last.Add(keep)) {
		t.Fatalf("the oldest entry expires at %v, got %v", c.entries[0].last.Add(keep), next)
	}
	if data, _ := os.ReadFile(filepath.Join(home, "calls")); string(data) != "run\n" {
		t.Fatal("cache miss")
	}
	write(path, `{"timestamp":"`+stamp+`","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":0,"window_minutes":300},"secondary":{"used_percent":30,"window_minutes":10080}}}}`)
	if r := codex(home)[0]; r.Short.Used != 0 || r.Week.Used != 30 {
		t.Fatal(r)
	}
}
