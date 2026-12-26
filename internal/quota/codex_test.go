package quota

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fakeCodex(t *testing.T, reply string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", home)
	t.Setenv("PATH", home)
	script := `#!/bin/sh
echo "$*" >> "$HOME/calls"
echo $$ > "$HOME/pid"
[ "$*" = app-server ] || exit 1
expect() {
	IFS= read -r line || exit 2
	case "$line" in *\"method\":\""$1"\"*) ;; *) exit 3;; esac
}
expect initialize
echo '{"id":1,"result":{"userAgent":"test"}}'
expect initialized
expect account/rateLimits/read
echo '{"method":"account/rateLimits/updated","params":{}}'
` + reply
	if err := os.WriteFile(filepath.Join(home, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		data, err := os.ReadFile(filepath.Join(home, "pid"))
		if err != nil {
			t.Error(err)
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			t.Error(err)
			return
		}
		if p, err := os.FindProcess(pid); err == nil {
			defer p.Release()
			if p.Signal(syscall.Signal(0)) == nil {
				t.Errorf("codex process %d is still running", pid)
			}
		}
	})
	return home
}

func rollout(t *testing.T, home string, at time.Time, id string, used int) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "12", "26")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"timestamp":%q,"payload":{"type":"token_count","rate_limits":{"limit_id":%q,"secondary":{"used_percent":%d,"window_minutes":10080}}}}`, at.UTC().Format(time.RFC3339Nano), id, used)
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCodexLive(t *testing.T) {
	home := fakeCodex(t, `echo '{"id":2,"result":{"rateLimits":{"limitId":"codex","secondary":{"usedPercent":0,"windowDurationMins":10080}},"rateLimitsByLimitId":{"spark":{"primary":{"usedPercent":7,"windowDurationMins":300},"secondary":null},"codex":{"primary":null,"secondary":{"usedPercent":0,"windowDurationMins":10080,"resetsAt":1900000000}}}}}'
exec /bin/sleep 30`)
	rollout(t, home, time.Now().Add(-24*time.Hour), "codex", 58)
	var c Cache
	start := time.Now()
	rows, _ := c.Plans(t.Context())
	if len(rows) != 2 || rows[0].Model != "" || rows[0].Week == nil || rows[0].Week.Used != 0 || rows[0].Week.Reset == "" || rows[0].Short != nil || rows[0].At.Before(start) || rows[1].Model != "spark" || rows[1].Short.Used != 7 || rows[1].Week != nil {
		t.Fatalf("live limits: %+v", rows)
	}
	if calls, _ := os.ReadFile(filepath.Join(home, "calls")); string(calls) != "app-server\n" || time.Since(start) > 2*time.Second {
		t.Fatalf("calls: %q, took %v", calls, time.Since(start))
	}
}

func TestCodexLogFallback(t *testing.T) {
	for _, reply := range []string{`echo '{"id":2,"error":{"code":-1,"message":"signed out"}}'`, "exit 1", "exec /bin/sleep 30"} {
		t.Run(reply, func(t *testing.T) {
			home := fakeCodex(t, reply)
			at := time.Now().Add(-time.Hour)
			rollout(t, home, at, "codex", 58)
			rollout(t, home, at.Add(time.Minute), "spark", 10)
			var c Cache
			start := time.Now()
			rows, _ := c.Plans(t.Context())
			if len(rows) != 2 || !rows[0].At.Equal(at) || rows[0].Week.Used != 58 || rows[1].Model != "spark" || rows[1].Week.Used != 10 || time.Since(start) > 4*time.Second {
				t.Fatalf("fallback: %+v", rows)
			}
			if strings.HasPrefix(reply, "exec") {
				return
			}
			rollout(t, home, at.Add(-time.Hour), "codex", 17)
			if err := os.Remove(filepath.Join(home, "sessions", "2026", "12", "26", "spark.jsonl")); err != nil {
				t.Fatal(err)
			}
			c.entries[1].last = start.Add(-time.Hour)
			rows, _ = c.Plans(t.Context())
			if len(rows) != 2 || !strings.Contains(rows[0].Text(time.Now()), "58%") || rows[1].Model != "spark" || rows[1].Week.Used != 10 {
				t.Fatalf("older log replaced newer reading: %+v", rows)
			}
		})
	}
}

func TestCodexFutureQuota(t *testing.T) {
	home := fakeCodex(t, `[ -e "$HOME/live" ] || exit 1
echo '{"id":2,"result":{"rateLimits":{"secondary":{"usedPercent":0,"windowDurationMins":10080}}}}'`)
	future := time.Now().Add(24 * time.Hour)
	rollout(t, home, future, "codex", 58)
	var c Cache
	if rows, _ := c.Plans(t.Context()); len(rows) != 0 {
		t.Fatalf("future fallback: %+v", rows)
	}
	c.entries[1].rows = []Reading{{Harness: "codex", At: future, Week: &Window{Minutes: 10080, Used: 58}}}
	c.entries[1].last = time.Time{}
	if err := os.WriteFile(filepath.Join(home, "live"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	rows, _ := c.Plans(t.Context())
	if len(rows) != 1 || rows[0].Week == nil || rows[0].Week.Used != 0 || rows[0].EarlyReset != 0 {
		t.Fatalf("live reset: %+v", rows)
	}
}

func TestQuotaOutputLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", home)
	for _, name := range []string{"claude", "agy"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("#!/bin/sh\necho 'Current session: 45% used'\nprintf 'Gemini\\tWeekly\\t20%%\\n'\n/usr/bin/head -c 1200000 /dev/zero\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	var c Cache
	rows, _ := c.Plans(t.Context())
	if len(rows) != 0 {
		t.Fatal(rows)
	}
}

func fakeCodexProfiles(t *testing.T, c *Cache) (string, func(string) []Reading) {
	t.Helper()
	home := fakeCodex(t, `read -r who used < "$HOME/profile"
[ "$who" != unknown ] || exit 1
if [ "$used" = offline ]; then
	echo '{"id":2,"error":{"code":-1,"message":"offline"}}'
else
	printf '{"id":2,"result":{"rateLimits":{"secondary":{"usedPercent":%s,"windowDurationMins":10080,"resetsAt":4102444800}}}}\n' "$used"
fi
expect account/read
printf '{"id":3,"result":{"userId":"%s","account":{"workspaceName":"private-team"}}}\n' "$who"`)
	read := func(state string) []Reading {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "profile"), []byte(state+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		c.entries[1].last = time.Time{}
		rows, _ := c.Plans(t.Context())
		data, err := json.Marshal(rows)
		if err != nil || strings.Contains(string(data), "private-") {
			t.Fatal("profile in reply")
		}
		return rows
	}
	return home, read
}

func TestCodexQuotaAccounts(t *testing.T) {
	var c Cache
	notices := 0
	c.OnReset = func(string, string) { notices++ }
	home, read := fakeCodexProfiles(t, &c)
	read("private-a 58")
	if r := read("private-b 0"); len(r) != 1 || r[0].Week.Used != 0 || notices != 0 {
		t.Fatal("account change counted as a reset")
	}
	if r := read("private-c offline"); len(r) != 0 {
		t.Fatalf("previous account after a switch: %+v", r)
	}
	rollout(t, home, time.Now().Add(-20*time.Second), "codex", 58)
	r := read("private-c offline")
	if len(r) != 1 || !r[0].Unverified || !strings.Contains(r[0].Text(time.Now()), "unverified") {
		t.Fatal(r)
	}
	read("private-c 0")
	if notices != 0 {
		t.Fatal("unverified baseline caused a reset")
	}
	for _, state := range []string{"private-c 58", "private-c 0", "private-c 20", "private-c 0"} {
		read(state)
	}
	if notices != 2 {
		t.Fatalf("got %d notices for two drops", notices)
	}
}

func TestCodexQuotaPartialReply(t *testing.T) {
	home := fakeCodex(t, `if [ -f "$HOME/partial" ];then
echo '{"id":2,"result":{"rateLimits":{"secondary":{"usedPercent":12,"windowDurationMins":10080}}}}'
else
echo '{"id":2,"result":{"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":55,"windowDurationMins":300}},"spark":{"secondary":{"usedPercent":17,"windowDurationMins":10080,"resetsAt":4102444800}}}}}'
fi
expect account/read
echo '{"id":3,"result":{"userId":"same","account":{}}}'`)
	var c Cache
	c.Plans(t.Context())
	at := time.Now()
	rollout(t, home, at, "spark", 19)
	rollout(t, home, at, "retired", 67)
	if err := os.WriteFile(filepath.Join(home, "partial"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	c.entries[1].last = time.Time{}
	rows, _ := c.Plans(t.Context())
	if len(rows) != 2 || rows[0].Week.Used != 12 || rows[0].Short != nil || rows[1].Model != "spark" || !rows[1].At.Equal(at) || rows[1].Week.Used != 19 || !rows[1].Unverified {
		t.Fatal(rows)
	}
	if err := os.Remove(filepath.Join(home, "partial")); err != nil {
		t.Fatal(err)
	}
	c.entries[1].last = time.Time{}
	rows, _ = c.Plans(t.Context())
	if len(rows) != 2 || rows[1].EarlyReset != 0 || rows[1].Unverified || rows[1].Week.Used != 17 {
		t.Fatalf("compared against a log from an unknown account: %+v", rows)
	}
}

func TestCodexQuotaLiteralHome(t *testing.T) {
	home := fakeCodex(t, `[ "$CODEX_HOME" = "$HOME/a[b]" ] && echo yes > "$HOME/literal"
exit 1`)
	cwd := t.TempDir()
	t.Chdir(cwd)
	t.Setenv("CODEX_HOME", "a[b]")
	for _, dir := range []string{filepath.Join(cwd, "ab"), filepath.Join(home, "ab")} {
		rollout(t, dir, time.Now(), "codex", 58)
	}
	rollout(t, filepath.Join(home, "a[b]"), time.Now().Add(-time.Minute), "codex", 7)
	var c Cache
	rows, _ := c.Plans(t.Context())
	if _, err := os.Stat(filepath.Join(home, "literal")); err != nil || len(rows) != 1 || rows[0].Week.Used != 7 {
		t.Fatalf("root mismatch: %v %+v", err, rows)
	}
}

func TestCodexQuotaDuplicateReplies(t *testing.T) {
	fakeCodex(t, `echo '{"id":2,"result":{"rateLimits":{"secondary":{"usedPercent":7,"windowDurationMins":10080}}}}'
for i in 1 2 3 4 5; do
	echo '{"id":2,"result":{"rateLimits":{"secondary":{"usedPercent":58,"windowDurationMins":10080}}}}'
done
expect account/read
echo '{"id":3,"result":{"userId":"same","account":{}}}'`)
	var c Cache
	rows, _ := c.Plans(t.Context())
	if len(rows) != 1 || rows[0].Week.Used != 7 || c.entries[1].scope.account == 0 {
		t.Fatal(rows)
	}
}

func TestCodexQuotaFailedRefresh(t *testing.T) {
	for _, name := range []string{"with older log", "without log"} {
		t.Run(name, func(t *testing.T) {
			var c Cache
			c.OnReset = func(_, msg string) { t.Errorf("compared across a gap: %s", msg) }
			home, read := fakeCodexProfiles(t, &c)
			if name == "with older log" {
				rollout(t, home, time.Now().Add(-24*time.Hour), "codex", 58)
			}
			first := read("a 0")
			if len(first) != 1 || first[0].Week == nil || first[0].Week.Used != 0 || first[0].Unverified {
				t.Fatal(first)
			}
			for _, state := range []string{"unknown offline", "unknown offline", "a offline", "unknown offline"} {
				rows := read(state)
				if len(rows) != 1 || rows[0].Week == nil || rows[0].Week.Used != 0 || !rows[0].At.Equal(first[0].At) ||
					!rows[0].Stale || !rows[0].Unverified {
					t.Fatalf("%s lost last live reading: %+v", state, rows)
				}
				if line := rows[0].Text(time.Now()); !strings.Contains(line, "0%") || !strings.Contains(line, "old reading") || !strings.Contains(line, "unverified") {
					t.Fatal(line)
				}
				linked := Fetch([]Request{{Host: "lab", Read: func() (json.RawMessage, error) {
					return json.Marshal(Result{Quota: rows})
				}}})[0]
				if linked.Err != nil || len(linked.Quota) != 1 || !linked.Quota[0].Stale || !linked.Quota[0].Unverified || linked.Quota[0].Week.Used != 0 {
					t.Fatalf("linked fallback: %+v", linked)
				}
			}
			if rows := read("b offline"); name == "without log" && len(rows) != 0 || name == "with older log" && (len(rows) != 1 || !rows[0].Unverified || rows[0].Week.Used != 58) {
				t.Fatalf("previous account after a switch: %+v", rows)
			}
			read("b 58")
			read("unknown offline")
			read("b 0")
			rollout(t, home, time.Now(), "codex", 7)
			if rows := read("unknown offline"); len(rows) != 1 || !rows[0].Unverified || rows[0].Week.Used != 7 {
				t.Fatalf("ignored a newer log: %+v", rows)
			}
		})
	}
}
