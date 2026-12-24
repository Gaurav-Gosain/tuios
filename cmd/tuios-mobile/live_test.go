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

// TestLiveTiles changes a session from outside while the tablet shows its
// tiles. Each change is on the screen within 200 ms.
func TestLiveTiles(t *testing.T) {
	l := startLive(t, 1280, 800)
	l.tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	l.newPane("alpha", 0)
	l.newPane("beta", 0)
	l.until("the session is listed", func() bool { return l.tt.HasText(liveSession) })
	if err := l.tt.Click(liveSession); err != nil {
		t.Fatal(err)
	}
	l.until("the tiles show", func() bool { return l.tt.HasText("alpha") && l.tt.HasText("beta") })
	l.shot("tiles")
	l.rest()
	l.do("new pane", "new-window", map[string]any{"name": "gamma", "focus": false}, l.has("gamma"))
	l.rest()
	l.do("rename a pane", "set-window", map[string]any{"window": "gamma", "name": "delta"}, l.has("delta"))
	l.rest()
	l.do("split a pane", "split-window", map[string]any{"window": "alpha", "side": "right", "name": "half", "focus": false}, l.has("half"))
	l.rest()
	l.do("move a pane away", "move-window", map[string]any{"window": "delta", "workspace": 3}, func(map[string]any) bool { return !l.tt.HasText("delta") && l.tt.HasText("Workspace 3") })
	l.rest()
	l.do("name a workspace", "set-workspace-name", map[string]any{"workspace": 3, "name": "review"}, l.has("review"))
	l.rest()
	l.do("close a workspace", "close-window", map[string]any{"window": "delta"}, l.lacks("review"))
	l.rest()
	l.do("zoom a pane", "zoom-window", map[string]any{"window": "beta", "zoom": true}, l.has("Show workspace"))
	l.rest()
	l.do("zoom back", "zoom-window", map[string]any{"window": "beta", "zoom": false}, l.lacks("Show workspace"))
	l.rest()
	l.do("close a pane", "close-window", map[string]any{"window": "beta"}, l.lacks("beta"))
	l.rest()
	l.do("new session", "new-session", map[string]any{"name": "other"}, l.has("other"))
	l.rest()
	l.do("close a session", "kill-session", map[string]any{"session": "other"}, l.lacks("other"))
}

// TestLivePane closes, ends and renames what the open pane shows. The app says
// what happened and goes to the pane next to it, never to a pane that hangs.
func TestLivePane(t *testing.T) {
	l := startLive(t, 393, 852)
	l.newPane("alpha", 0)
	l.newPane("beta", 0)
	l.newPane("gamma", 0)
	l.newPane("far", 4)
	l.until("the session is listed", func() bool { return l.tt.HasText(liveSession) })
	click := func(s string) {
		t.Helper()
		l.until(s+" is on the screen", func() bool { return l.tt.HasText(s) })
		if err := l.tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	open := func(name string) func(map[string]any) bool {
		return func(map[string]any) bool {
			texts := l.tt.Texts()
			i := slices.Index(texts, "Back")
			return i >= 0 && i+1 < len(texts) && texts[i+1] == name
		}
	}
	click(liveSession)
	l.rest()
	l.do("new pane in the list", "new-window", map[string]any{"name": "late", "focus": false}, l.has("late"))
	l.rest()
	l.do("close a pane in the list", "close-window", map[string]any{"window": "late"}, l.lacks("late"))
	click("alpha")
	l.until("alpha opens", func() bool { return open("alpha")(nil) })
	click("beta")
	l.until("beta opens", func() bool { return open("beta")(nil) })
	l.rest()
	l.do("close the open pane", "close-window", map[string]any{"window": "beta"}, func(map[string]any) bool {
		return open("alpha")(nil) && l.tt.HasText("The pane beta closed.")
	})
	l.shot("neighbor")
	l.rest()
	l.do("agent asks", "set-agent-state", map[string]any{"window": "alpha", "state": "needs_input", "message": "Which port?", "harness": "claude", "kind": "question"}, l.has("· claude"))
	l.rest()
	l.do("agent leaves", "set-agent-state", map[string]any{"window": "alpha", "state": "none"}, func(map[string]any) bool { return !l.tt.HasText("· claude") })
	l.rest()
	l.do("new pane in the strip", "new-window", map[string]any{"name": "fresh", "focus": false}, l.has("fresh"))
	l.rest()
	l.do("program ends", "send-text", map[string]any{"window": "alpha", "text": "exit\r"}, func(map[string]any) bool { return l.tt.HasText("The pane alpha closed.") })
	l.rest()
	l.do("rename the session", "rename-session", map[string]any{"name": "play"}, func(map[string]any) bool {
		for _, s := range l.tt.Texts() {
			if strings.Contains(s, "play · ") {
				return true
			}
		}
		return false
	})
	l.rest()
	l.do("end the session", "kill-session", map[string]any{"session": "play"}, l.has("The session play ended."))
	l.shot("ended")
}

func shown(dir string) string {
	if parts := strings.Split(dir, "/"); len(parts) > 3 {
		return ".../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return dir
}

// TestLiveNoPanes closes every pane of a session and opens a new one from the
// screen that shows then, on a phone and on a tablet.
func TestLiveNoPanes(t *testing.T) {
	for name, size := range map[string][2]int{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			click := func(s string) {
				t.Helper()
				l.until(s+" is on the screen", func() bool { return l.tt.HasText(s) })
				if err := l.tt.Click(s); err != nil {
					t.Fatal(err)
				}
			}
			click(liveSession)
			ws, err := l.b.Windows(l.machine, liveSession)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range ws {
				if _, err := l.b.Do(l.machine, "close-window", map[string]any{"session": liveSession, "window": w.ID}); err != nil {
					t.Fatal(err)
				}
			}
			l.until("the session without panes shows", func() bool { return l.tt.HasText("New pane") })
			l.rest()
			l.shot("empty")
			if where := l.machine + " · " + shown(l.base); !l.tt.HasText(where) {
				t.Errorf("the screen does not say %q: %q", where, l.tt.Texts())
			}
			click("New pane")
			l.until("the new pane shows", func() bool { return !l.tt.HasText("New pane") })
			ws, err = l.b.Windows(l.machine, liveSession)
			if err != nil || len(ws) != 1 || ws[0].Cwd != l.base {
				t.Fatalf("the session has the panes %v, want one in %s: %v", ws, l.base, err)
			}
			l.rest()
			l.shot("opened")
		})
	}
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
