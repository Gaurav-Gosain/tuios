package quota

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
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
	write(filepath.Join(home, "codex"), "#!/bin/sh\n[ \"$*\" = \"login status\" ]\n")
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
	reset := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	path := filepath.Join(dir, "rollout.jsonl")
	write(path, `{"timestamp":"`+stamp+`","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":3,"window_minutes":10080,"resets_at":`+reset+`}}}}
{"payload":{"rate_limits":null}}
{`)
	var c Cache
	if rows, next := c.Read(t.Context(), nil); len(rows) != 0 || !next.IsZero() {
		t.Fatal("idle read")
	}
	rows, next := c.Plans(t.Context())
	if len(rows) != 4 || next.IsZero() {
		t.Fatalf("%+v", rows)
	}
	if got := rows[0].Text(time.Now()); !strings.Contains(got, "20% of the week used, resets Dec 23, 12pm") || !strings.Contains(got, "0% of 5h used, resets 4pm") {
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
	c.entries[0].last = time.Now().Add(-9*time.Minute - 30*time.Second)
	if _, next := c.Read(t.Context(), map[string]bool{"claude-code": true, "codex": true}); !next.Equal(c.entries[0].last.Add(keep)) {
		t.Fatalf("the oldest entry expires at %v, got %v", c.entries[0].last.Add(keep), next)
	}
	if data, _ := os.ReadFile(filepath.Join(home, "calls")); string(data) != "run\n" {
		t.Fatal("cache miss")
	}
	write(path, `{"timestamp":"`+stamp+`","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":0,"window_minutes":300},"secondary":{"used_percent":30,"window_minutes":10080}}}}`)
	if r := codexLogs(t.Context(), codexRoot(home), nil)[""]; r.Short.Used != 0 || r.Week.Used != 30 {
		t.Fatal(r)
	}
}

func TestPlansWithoutPanes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", home)
	if err := os.WriteFile(filepath.Join(home, "codex"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Hour)
	var c Cache
	for i := range c.entries {
		c.entries[i].last = time.Now()
	}
	c.entries[1].rows = []Reading{{Harness: "codex", At: at, Short: &Window{Minutes: 300, Used: 50, Reset: at.Add(3 * time.Hour).Format(time.RFC3339)}}}
	rows, _ := c.Plans(t.Context())
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	w := rows[0].Short
	w.forecast(at)
	if w.LastsUntil != at.Add(2*time.Hour).Format(time.RFC3339) || !strings.Contains(rows[0].Text(at), "lasts until") {
		t.Fatal(w)
	}
	w.Used = 10
	w.forecast(at)
	if w.LastsUntil != at.Add(3*time.Hour).Format(time.RFC3339) {
		t.Fatal(w)
	}
	if parse("claude-code", "Current session: 20% used, resets secret-token")[0].Short.Reset != "" {
		t.Fatal("unexpected reset text")
	}
}

func TestHostPlans(t *testing.T) {
	read := func() (json.RawMessage, error) {
		return json.RawMessage(`{"quota":[{"host":"wrong","harness":"codex","read_at":"2026-12-24T00:00:00Z","week":{"used_percent":15},"token":"secret"}]}`), nil
	}
	results := Fetch([]Request{{Host: "local", Read: read}, {Host: "lab", Read: read}})
	for i, host := range []string{"local", "lab"} {
		r := results[i].Quota[0]
		data, err := json.Marshal(r)
		if err != nil || strings.Contains(string(data), "secret") || !strings.HasPrefix(r.Text(r.At), host+"  Codex") {
			t.Fatal(r, err)
		}
	}
}

// TestFetchCleansTheTextOfAnotherMachine: a reading holds text that another
// machine chose. None of it reaches the terminal as an escape or a new line.
func TestFetchCleansTheTextOfAnotherMachine(t *testing.T) {
	const c1, bidi = "\xc2\x9b", "\xe2\x80\xae"
	bad := "x\x1b]2;title\a\x1b[2J\nlocal  Codex  0% used" + c1 + bidi
	raw, err := json.Marshal(map[string]any{"quota": []Reading{{
		Harness: bad, Model: bad, At: time.Now(),
		Week:  &Window{Used: 1, Reset: bad, LastsUntil: bad},
		Short: &Window{Used: 2, Reset: bad, LastsUntil: bad},
	}, {
		Harness: "codex", Model: "gpt 5", At: time.Now(), Week: &Window{Used: 1, Reset: "Dec 26, 3pm"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	rows := Fetch([]Request{{Host: "lab", Read: func() (json.RawMessage, error) { return raw, nil }}})[0].Quota
	r := rows[0]
	for _, s := range []string{r.Text(time.Now()), r.Harness, r.Model, r.Week.Reset, r.Week.LastsUntil, r.Short.Reset, r.Short.LastsUntil} {
		if strings.ContainsAny(s, "\x1b\a\n"+c1+bidi) {
			t.Errorf("control characters of the other machine are left: %q", s)
		}
	}
	if r := rows[1]; r.Harness != "codex" || r.Model != "gpt 5" || r.Week.Reset != "Dec 26, 3pm" {
		t.Errorf("plain text changed: %+v", r)
	}
}

func TestExpiredPlansReturnDuringRefresh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("PATH", home)
	for _, name := range []string{"codex", "claude", "agy"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(`#!/bin/sh
while [ ! -f "$HOME/release" ]; do /bin/sleep 0.02; done
echo "Current session: 42% used"
`), 0700); err != nil {
			t.Fatal(err)
		}
	}
	var c Cache
	old := time.Now().Add(-2 * keep)
	for i, h := range harnesses {
		c.entries[i].last = old
		c.entries[i].rows = []Reading{{Harness: h, At: old, Short: &Window{Used: 10}}}
	}
	done := make(chan []Reading, 1)
	go func() { rows, _ := c.Plans(t.Context()); done <- rows }()
	select {
	case rows := <-done:
		if len(rows) != 3 || rows[0].Age < 1200 || rows[0].Short.Used != 10 {
			t.Errorf("cached plans: %+v", rows)
		}
	case <-time.After(5 * time.Second):
		t.Error("plans waited too long for refresh")
	}
	if err := os.WriteFile(filepath.Join(home, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for i := range c.entries {
		e := &c.entries[i]
		e.mu.Lock()
		pending := e.refreshing
		e.mu.Unlock()
		if pending != nil {
			select {
			case <-pending:
			case <-time.After(3 * time.Second):
				t.Fatal("refresh did not finish")
			}
		}
	}
	rows, _ := c.Plans(t.Context())
	if len(rows) != 3 || rows[0].Short.Used != 42 || rows[0].Age >= 1200 || rows[2].Short.Used != 10 {
		t.Fatalf("refreshed plans: %+v", rows)
	}
}

func TestClaudeLineWithElapsedTimeHasAReset(t *testing.T) {
	rows := parse("claude-code", "Current session: 71% used · 4h 35m of 5h · resets Dec 24, 12:10pm (Asia/Dubai)\nCurrent week (all models): 36% used · day 1 of 7 · resets Dec 30, 12pm (Asia/Dubai)\nCurrent week (Fable): 0% used · resets Dec 30, 12pm (Asia/Dubai)")
	if len(rows) != 1 || rows[0].Short.Used != 71 || rows[0].Week.Used != 36 {
		t.Fatalf("rows: %+v", rows)
	}
	at := time.Date(2026, 12, 24, 11, 45, 0, 0, time.Local)
	if got := resetTime(rows[0].Short.Reset, at); !got.Equal(at.Add(25 * time.Minute)) {
		t.Errorf("session reset %q reads as %v", rows[0].Short.Reset, got)
	}
	if got := resetTime(rows[0].Week.Reset, at); got.Day() != 30 || got.Hour() != 12 {
		t.Errorf("week reset %q reads as %v", rows[0].Week.Reset, got)
	}
}
