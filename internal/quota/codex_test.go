package quota

import (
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
