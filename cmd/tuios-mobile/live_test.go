//go:build mygo0

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func shown(dir string) string {
	if parts := strings.Split(dir, "/"); len(parts) > 4 {
		return "/" + parts[1] + "/.../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return dir
}

// TestLiveStartAgent starts an agent from the screen of a session without
// panes, first in the folder of the session and then in one chosen there. The
// agent is a stand-in program that prints its folder.
func TestLiveStartAgent(t *testing.T) {
	for name, size := range map[string][2]int{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			project := filepath.Join(l.base, "project")
			if err := os.Mkdir(project, 0o700); err != nil {
				t.Fatal(err)
			}
			run := func(verb string, params map[string]any) {
				t.Helper()
				if _, err := l.b.Do(l.machine, verb, params); err != nil {
					t.Fatalf("%s: %v", verb, err)
				}
			}
			click := func(s string) {
				t.Helper()
				l.until(s+" is on the screen", func() bool { _, ok := l.tt.Access(s); return ok })
				if err := l.tt.Click(s); err != nil {
					t.Fatal(err)
				}
			}
			clear := func() {
				t.Helper()
				ws, err := l.b.Windows(l.machine, liveSession)
				if err != nil {
					t.Fatal(err)
				}
				for _, w := range ws {
					run("close-window", map[string]any{"session": liveSession, "window": w.ID})
				}
				l.until("the session without panes shows", func() bool { _, ok := l.tt.Access("Start Claude Code"); return ok })
				l.rest()
			}
			started := func(dir, shot string) {
				t.Helper()
				var ws []dc.WindowRow
				l.until("the agent runs in "+dir, func() bool {
					ws, _ = l.b.Windows(l.machine, liveSession)
					return len(ws) == 1 && ws[0].Cwd == dir
				})
				out, err := l.b.Do(l.machine, "capture-pane", map[string]any{"session": liveSession, "window": ws[0].ID, "unwrap": true})
				if text, _ := out["content"].(string); err != nil || !strings.Contains(text, "stand-in agent in "+dir) {
					t.Fatalf("the pane shows %q: %v", text, err)
				}
				l.until("the app leaves the screen", func() bool { _, ok := l.tt.Access("Start Claude Code"); return !ok })
				l.rest()
				l.shot(shot)
			}
			run("start-agent", map[string]any{"session": "other", "agent": "claude", "cwd": project, "no_wait": true})
			click(liveSession)
			clear()
			click("Start Claude Code")
			started(l.base, "own-folder")
			clear()
			click("Open in " + project)
			l.rest()
			l.shot("chosen")
			click("Start Claude Code")
			started(project, "chosen-folder")
		})
	}
}
