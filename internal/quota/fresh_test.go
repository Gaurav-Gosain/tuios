package quota

import (
	"encoding/json"
	"fmt"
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
