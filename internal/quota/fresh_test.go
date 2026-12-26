package quota

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOldHostQuota(t *testing.T) {
	at := time.Now().Add(-90 * time.Minute)
	read := func() (json.RawMessage, error) {
		return fmt.Appendf(nil, `{"quota":[{"harness":"codex","read_at":%q,"week":{"used_percent":58,"window_minutes":10080,"resets_at":%q,"lasts_until":%q},"short":{"used_percent":7,"window_minutes":300}}]}`, at.Format(time.RFC3339), at.Add(time.Hour).Format(time.RFC3339), at.Format(time.RFC3339)), nil
	}
	r := Fetch([]Request{{Host: "linked", Read: read}})[0].Quota[0]
	data, err := json.Marshal(r)
	if err != nil || r.Week != nil || !strings.Contains(string(data), `"stale":true`) || !strings.Contains(string(data), `"reset_windows":[10080]`) || strings.Contains(string(data), "lasts_until") || r.Age < 5400 || r.Top() != r.Short {
		t.Errorf("JSON: %s, %v", data, err)
	}
	text := r.Text(time.Now())
	for _, want := range []string{"linked", "reset", "no new reading", "7%", "old"} {
		if strings.Contains(text, "58%") || !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
}

func TestPlansWaitForRefresh(t *testing.T) {
	home := fakeCodex(t, `/bin/sleep 0.1
echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":11,"windowDurationMins":300}}}}'`)
	rollout(t, home, time.Now().Add(-time.Hour), "codex", 58)
	var c Cache
	start := time.Now()
	for i, h := range harnesses {
		old := start.Add(-2 * time.Minute)
		c.entries[i].last = old
		c.entries[i].rows = []Reading{{Harness: h, At: old, Short: &Window{Used: 58, Minutes: 300}}}
	}
	rows, next := c.Plans(t.Context())
	if len(rows) != 3 || rows[1].Short == nil || rows[1].Short.Used != 11 || next.After(time.Now().Add(time.Minute)) || !c.entries[0].last.Equal(start.Add(-2*time.Minute)) {
		t.Fatalf("plans: %+v next: %s", rows, next)
	}
}

func TestEarlyQuotaReset(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reset time.Duration
		want  bool
	}{
		{"early", time.Hour, true},
		{"scheduled", -time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c Cache
			var notices []string
			c.OnReset = func(name, message string) { notices = append(notices, name+" "+message) }
			home := fakeCodex(t, fmt.Sprintf(`used=58
[ ! -f "$HOME/reset" ] || used=0
printf '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":%%s,"windowDurationMins":300,"resetsAt":%[1]d},"secondary":{"usedPercent":%%s,"windowDurationMins":10080,"resetsAt":%[1]d}}}}\n' "$used" "$used"
expect account/read
echo '{"id":3,"result":{"userId":"first","account":{"type":"chatgpt"}}}'`, time.Now().Add(tc.reset).Unix()))
			active := map[string]bool{"codex": true}
			c.Read(t.Context(), active)
			if err := os.WriteFile(filepath.Join(home, "reset"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			e := &c.entries[1]
			e.last = time.Time{}
			rows, _ := c.Read(t.Context(), active)
			if len(rows) != 1 {
				t.Fatal(rows)
			}
			line := rows[0].Text(time.Now())
			if strings.Contains(line, "Codex was reset: 0% of the week used") != tc.want || strings.Count(line, "was reset") > 1 {
				t.Fatalf("unexpected reset: %s", line)
			}
			e.last = time.Time{}
			rows, _ = c.Read(t.Context(), active)
			if strings.Contains(rows[0].Text(time.Now()), "was reset") {
				t.Fatal("repeated reset")
			}
			if tc.want && (len(notices) != 1 || notices[0] != "Codex Codex was reset: 0% of the week used") || !tc.want && len(notices) != 0 {
				t.Fatal(notices)
			}
		})
	}
}

func TestQuotaHostClocks(t *testing.T) {
	for _, tc := range []struct {
		skew time.Duration
		age  int64
		text string
	}{
		{-10 * time.Minute, 0, "0s ago"}, {10 * time.Minute, 120, "2m ago"},
	} {
		at := time.Now().Add(tc.skew)
		read := func() (json.RawMessage, error) {
			return fmt.Appendf(nil, `{"quota":[{"harness":"codex","read_at":%q,"age_seconds":%d,"week":{"used_percent":58,"window_minutes":10080,"resets_at":%q}}]}`, at.Format(time.RFC3339Nano), tc.age, at.Add(5*time.Minute).Format(time.RFC3339Nano)), nil
		}
		row := Fetch([]Request{{Host: "lab", Read: read}})[0].Quota[0]
		now := time.Now()
		if row.Age != tc.age || row.Week == nil || !strings.Contains(row.Text(now), tc.text) || row.Current(now.Add(5*time.Minute)).Week != nil {
			t.Fatalf("clock offset %v: %s", tc.skew, row.Text(now))
		}
	}
}

func TestQuotaSlowHost(t *testing.T) {
	at := time.Now().Add(-59 * time.Second)
	a := Request{Host: "a", Read: func() (json.RawMessage, error) {
		return fmt.Appendf(nil, `{"quota":[{"harness":"codex","read_at":%q,"week":{"used_percent":58,"window_minutes":10080,"resets_at":%q}}]}`, at.Format(time.RFC3339Nano), at.Add(time.Minute).Format(time.RFC3339Nano)), nil
	}}
	b := Request{Host: "b", Read: func() (json.RawMessage, error) {
		time.Sleep(1100 * time.Millisecond)
		return json.RawMessage(`{"quota":[]}`), nil
	}}
	row := Fetch([]Request{a, b})[0].Quota[0]
	data, err := json.Marshal(row)
	if err != nil || !row.Stale || row.Age < 60 || strings.Contains(string(data), "used_percent") {
		t.Fatalf("late JSON: %s", data)
	}
}

func TestQuotaUncertainDrop(t *testing.T) {
	for _, reset := range []string{"", time.Now().Weekday().String()} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("PATH", home)
		script := "#!/bin/sh\nleft=42\n[ ! -f changed ] || left=100\nprintf 'Gemini\\tWeekly\\t%s%%\\t" + reset + "\\n' \"$left\"\n"
		if err := os.WriteFile(filepath.Join(home, "agy"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		var c Cache
		active := map[string]bool{"antigravity": true}
		c.Read(t.Context(), active)
		if err := os.WriteFile(filepath.Join(home, "changed"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		c.entries[2].last = time.Time{}
		rows, _ := c.Read(t.Context(), active)
		if len(rows) != 1 || rows[0].EarlyReset != 0 || !strings.Contains(rows[0].ResetNotice(), "usage fell") || !strings.Contains(rows[0].Text(time.Now()), "usage fell") {
			t.Fatalf("uncertain deadline %q: %+v", reset, rows)
		}
	}
}
