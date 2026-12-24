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

// TestAgentsQuota reads the plans of three stub programs, first with tuios
// quota on 80 columns and first with the Agents view on 200. Each stub writes
// down that it ran. Until a person asks, with no agent and with three, that
// file must be missing.
func TestAgentsQuota(t *testing.T) {
	for _, theme := range []string{"tokyonight", "catppuccin_latte"} {
		for _, cols := range []int{80, 200} {
			name := fmt.Sprintf("quota-%s-%d", theme, cols)
			t.Run(name, func(t *testing.T) {
				base := t.TempDir()
				stubs := t.TempDir()
				ran := filepath.Join(stubs, "ran")
				starts := func() string {
					data, err := os.ReadFile(ran)
					if err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
					return string(data)
				}
				unasked := func(when string) {
					t.Helper()
					stayTrue(t, "tuios starts no program to read a plan "+when+" until a person asks", 2*time.Second, func() (bool, string) {
						s := starts()
						return s == "", s
					})
				}
				for name, out := range map[string]string{
					"codex":  "",
					"claude": "Current session: 34%% used, resets Dec 23, 11:10am (Asia/Dubai)\\nCurrent week (all models): 35%% used, resets Dec 23, 12pm (Asia/Dubai)\\n",
					"agy":    "Gemini Models\\tWeekly Limit\\t81%%\\t2026-12-29T08:59:00Z\\nGemini Models\\tFive Hour Limit\\t85%%\\t2026-12-23T06:39:00Z\\nClaude and GPT models\\tWeekly Limit\\t18%%\\t2026-12-29T12:06:00Z\\nClaude and GPT models\\tFive Hour Limit\\t100%%\\t\\n",
				} {
					if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!/bin/sh\necho \""+name+" $*\" >> '"+ran+"'\nprintf '"+out+"'\n"), 0700); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("PATH", stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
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
				term := startIn(t, base, startOpts{cols: cols, rows: 24, args: []string{"attach", "review"}})
				if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
					t.Fatal(err)
				}
				if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
					t.Fatal(err)
				}
				waitWindowMode(t, term)
				unasked("with no agent")
				if cols == 80 {
					out, err := tuiosCLI(t, base, "quota", "--json")
					for _, h := range []string{"claude-code", "antigravity", "codex"} {
						if err != nil || !strings.Contains(out, `"harness":"`+h+`"`) {
							t.Fatalf("ASSERTION: tuios quota does not show the plan of %s: %v %s", h, err, out)
						}
					}
				}
				if out, err := tuiosCLI(t, base, "set-agent-state", "-s", "review", "working", "--harness", "codex", "-m", "Check the release notes"); err != nil {
					t.Fatalf("%v %s", err, out)
				}
				for _, h := range []string{"claude-code", "antigravity"} {
					if out, err := tuiosCLI(t, base, "new-window", "-s", "review", h); err != nil {
						t.Fatalf("%v %s", err, out)
					}
					if out, err := tuiosCLI(t, base, "set-agent-state", "-s", "review", "-w", h, "working", "--harness", h, "-m", "Check the release notes"); err != nil {
						t.Fatalf("%v %s", err, out)
					}
				}
				if cols != 80 {
					unasked("with three agents at work")
				}
				if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
					t.Fatal(err)
				}
				if err := term.WaitForText("82%", uiTimeout); err != nil {
					t.Fatalf("%v\n%s", err, term.Snapshot())
				}
				for _, h := range []string{"claude ", "agy ", "codex "} {
					if n := strings.Count(starts(), h); n != 1 {
						t.Fatalf("ASSERTION: %swas started %d times, want 1:\n%s", h, n, starts())
					}
				}
				if out, err := tuiosCLI(t, base, "quota"); err != nil || !strings.Contains(out, "20% of the week used") || !strings.Contains(out, "36% of 5h used") {
					t.Fatalf("%v %s", err, out)
				}
				if n := strings.Count(term.Snapshot(), "36% of 5h"); n != 1 {
					t.Fatalf("ASSERTION: the usage line shows the Codex limit with the most use %d times, want 1\n%s", n, term.Snapshot())
				}
				saveFrame(t, term, name)
				clickOnText(t, term, "82%")
				if err := term.WaitForText("2m ago", uiTimeout); err != nil {
					t.Fatalf("ASSERTION: a click on the usage line shows no details: %v\n%s", err, term.Snapshot())
				}
				if s := term.Snapshot(); !strings.Contains(s, "35% of the week") || !strings.Contains(s, "34% of 5h") {
					t.Fatalf("ASSERTION: the details miss a limit\n%s", s)
				}
				saveFrame(t, term, name+"-open")
			})
		}
	}
}
