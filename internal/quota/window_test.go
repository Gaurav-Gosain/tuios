package quota

import (
	"strings"
	"testing"
	"time"
)

func TestAntigravityQuotaWindows(t *testing.T) {
	rows := parse("antigravity", "Gemini\tWeekly Limit\t81%\tMonday\nGemini\tFive Hour Limit\t42%\t15:00\n")
	if len(rows) != 1 || rows[0].Short == nil || rows[0].Short.Used != 58 || rows[0].Week == nil || rows[0].Week.Used != 19 {
		t.Fatalf("missing windows: %+v", rows)
	}
	r := rows[0]
	r.At = time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
	if line := r.Text(r.At.Add(time.Hour)); strings.Contains(line, "58%") || !strings.Contains(line, "19%") || !strings.Contains(line, "no new reading") {
		t.Fatal(line)
	}
	if line := r.Text(r.At.AddDate(0, 0, 3)); strings.Contains(line, "%") {
		t.Fatal(line)
	}
}

func TestClaudeQuotaReset(t *testing.T) {
	at := time.Date(2026, 12, 26, 15, 59, 0, 0, time.FixedZone("local", 4*60*60))
	r := parseAt("claude-code", "Current session: 58% used, resets 4pm (Asia/Dubai)", at)[0]
	if line := r.Text(r.At.Add(time.Minute)); strings.Contains(line, "%") || !strings.Contains(line, "no new reading") {
		t.Fatal(line)
	}
	if line := r.Text(r.At); !strings.Contains(line, "58%") {
		t.Fatal(line)
	}
}

func TestClaudeQuotaDubaiFromUTC(t *testing.T) {
	at := time.Date(2026, 12, 26, 11, 59, 0, 0, time.UTC)
	r := parseAt("claude-code", "Current session: 58% used, resets 4pm (Asia/Dubai)", at)[0]
	if r.Current(r.At).Short == nil || r.Current(r.At.Add(time.Minute)).Short != nil {
		t.Fatalf("Dubai deadline at noon UTC: %s", r.Text(r.At.Add(time.Minute)))
	}
	if got := claudeReset("4pm (Unknown/Zone)", at); got != "" {
		t.Fatalf("assumed a deadline for an unknown zone: %s", got)
	}
}
