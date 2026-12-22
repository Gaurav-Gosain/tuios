package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestAgentsQuota(t *testing.T) {
	for _, theme := range []string{"tokyonight", "catppuccin_latte"} {
		for _, cols := range []int{80, 200} {
			name := fmt.Sprintf("quota-%s-%d", theme, cols)
			t.Run(name, func(t *testing.T) {
				base := t.TempDir()
				killDaemon(t, base)
				writeConfig(t, base, "[appearance]\ntheme = \""+theme+"\"\n")
				dir := filepath.Join(xdgDir(base, "HOME"), ".codex", "sessions", "2026", "12", "22")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				now := time.Now()
				data := fmt.Sprintf(`{"timestamp":%q,"payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":36,"window_minutes":300,"resets_at":%d},"secondary":{"used_percent":20,"window_minutes":10080,"resets_at":%d}}}}`, now.Add(-2*time.Minute).Format(time.RFC3339), now.Add(2*time.Hour).Unix(), now.Add(48*time.Hour).Unix())
				if err := os.WriteFile(filepath.Join(dir, "rollout.jsonl"), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
				if out, err := tuiosCLI(t, base, "new", "review", "--detach"); err != nil {
					t.Fatalf("%v %s", err, out)
				}
				if out, err := tuiosCLI(t, base, "quota", "--json"); err != nil || !strings.Contains(out, `"quota":[]`) {
					t.Fatalf("%v %s", err, out)
				}
				term := startIn(t, base, startOpts{cols: cols, rows: 24, args: []string{"attach", "review"}})
				if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
					t.Fatal(err)
				}
				if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
					t.Fatal(err)
				}
				waitWindowMode(t, term)
				if out, err := tuiosCLI(t, base, "set-agent-state", "-s", "review", "working", "--harness", "codex", "-m", "Check the release notes"); err != nil {
					t.Fatalf("%v %s", err, out)
				}
				if out, err := tuiosCLI(t, base, "quota"); err != nil || !strings.Contains(out, "20% of the week used") || !strings.Contains(out, "36% of 5h used") {
					t.Fatalf("%v %s", err, out)
				}
				if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
					t.Fatal(err)
				}
				if err := term.WaitForText("2m ago", uiTimeout); err != nil {
					t.Fatalf("%v\n%s", err, term.Snapshot())
				}
				saveFrame(t, term, name)
			})
		}
	}
}
