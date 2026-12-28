package main

import (
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func (l *live) click(name string) {
	l.t.Helper()
	l.until(name+" is on the screen", func() bool { return l.on(name) })
	if err := l.tt.Click(name); err != nil {
		l.t.Fatal(err)
	}
}

func (l *live) named(names ...string) func(map[string]any) bool {
	return func(map[string]any) bool {
		for _, n := range names {
			if !l.on(n) {
				return false
			}
		}
		return true
	}
}

func (l *live) unnamed(name string) func(map[string]any) bool {
	return func(map[string]any) bool { return !l.on(name) }
}

// TestLiveTiles changes a project from outside while the tablet shows its
// panes. Each change is on the screen within 200 ms.
func TestLiveTiles(t *testing.T) {
	l := startLive(t, 1280, 800)
	l.newPane("alpha", 0)
	l.newPane("beta", 0)
	l.app.SetTab(phone.TabTerminal)
	l.until("the panes show", func() bool { return l.on("Menu of alpha") && l.on("Menu of beta") })
	l.rest()
	l.do("new pane", "new-window", map[string]any{"name": "gamma", "focus": false}, l.named("Menu of gamma"))
	l.rest()
	l.do("rename a pane", "set-window", map[string]any{"window": "gamma", "name": "delta"}, l.named("Menu of delta"))
	l.rest()
	l.do("split a pane", "split-window", map[string]any{"window": "alpha", "side": "right", "name": "half", "focus": false}, l.named("Menu of half"))
	l.rest()
	l.shot("four")
	l.do("move a pane away", "move-window", map[string]any{"window": "delta", "workspace": 3}, func(map[string]any) bool { return !l.on("Menu of delta") && l.on("Workspace 3") })
	l.rest()
	l.do("name a workspace", "set-workspace-name", map[string]any{"workspace": 3, "name": "review"}, l.named("review"))
	l.rest()
	l.shot("workspaces")
	l.do("close a workspace", "close-window", map[string]any{"window": "delta"}, l.unnamed("review"))
	l.rest()
	l.do("zoom a pane", "zoom-window", map[string]any{"window": "beta", "zoom": true}, l.named("Show all panes"))
	l.rest()
	l.do("zoom back", "zoom-window", map[string]any{"window": "beta", "zoom": false}, l.unnamed("Show all panes"))
	l.rest()
	l.do("close a pane", "close-window", map[string]any{"window": "beta"}, l.unnamed("Menu of beta"))
	l.rest()
	l.app.SetTab(phone.TabProjects)
	l.do("new project", "new-session", map[string]any{"name": "other"}, l.has("other"))
	l.rest()
	l.shot("projects")
	l.do("end a project", "kill-session", map[string]any{"session": "other"}, l.lacks("other"))
}

// TestLivePane closes, ends and renames what the open pane shows. The app says
// what happened and goes to the pane next to it, never to a pane that hangs.
func TestLivePane(t *testing.T) {
	l := startLive(t, 393, 852)
	for _, n := range []string{"alpha", "beta", "gamma"} {
		l.newPane(n, 0)
	}
	l.newPane("far", 4)
	l.app.SetTab(phone.TabTerminal)
	l.click("alpha")
	l.until("alpha opens", func() bool { return l.on("Terminal alpha") })
	l.click("beta")
	l.until("beta opens", func() bool { return l.on("Terminal beta") })
	l.rest()
	l.do("close the open pane", "close-window", map[string]any{"window": "beta"}, func(map[string]any) bool {
		return l.on("Terminal alpha") && l.tt.HasText("The pane beta closed.")
	})
	l.shot("neighbor")
	l.rest()
	l.do("agent asks", "set-agent-state", map[string]any{"window": "alpha", "state": "needs_input", "message": "Which port?", "harness": "claude", "kind": "question"}, l.named("alpha, needs you"))
	l.rest()
	l.shot("asks")
	l.do("agent leaves", "set-agent-state", map[string]any{"window": "alpha", "state": "none"}, l.unnamed("alpha, needs you"))
	l.rest()
	l.do("new pane in the strip", "new-window", map[string]any{"name": "fresh", "focus": false}, l.named("fresh"))
	l.rest()
	l.do("program ends", "send-text", map[string]any{"window": "alpha", "text": "exit\r"}, func(map[string]any) bool { return l.tt.HasText("The pane alpha closed.") })
	l.rest()
	l.do("rename the project", "rename-session", map[string]any{"name": "play"}, l.named("Other terminals, play"))
	l.rest()
	l.do("another project takes the name", "new-session", map[string]any{"name": liveSession}, l.named("Other terminals, play"))
	l.rest()
	if !l.on("Other terminals, play") {
		t.Fatalf("the page follows the name: %q", l.tt.Texts())
	}
	l.do("end the project", "kill-session", map[string]any{"session": "play"}, l.has("The project play ended."))
	l.rest()
	l.shot("ended")
}

// TestLiveNoPanes closes every pane of a project and opens a new one from the
// page that shows then. The pane is in the folder of the project.
func TestLiveNoPanes(t *testing.T) {
	for name, size := range map[string][2]float32{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			l.app.SetTab(phone.TabTerminal)
			l.until("the project shows", func() bool { return l.on("Project menu") })
			ws, err := l.b.Windows(l.machine, liveSession)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range ws {
				if _, err := l.b.Do(l.machine, "close-window", map[string]any{"session": liveSession, "window": w.ID}); err != nil {
					t.Fatal(err)
				}
			}
			l.until("the page without panes shows", func() bool { return l.on("Open a terminal") })
			l.rest()
			l.shot("empty")
			l.click("Open a terminal")
			l.until("the new pane shows", func() bool { return !l.on("Open a terminal") })
			l.until("the machine has the pane", func() bool {
				ws, err = l.b.Windows(l.machine, liveSession)
				return err == nil && len(ws) == 1
			})
			base, err := filepath.EvalSymlinks(l.base)
			if err != nil {
				t.Fatal(err)
			}
			if ws[0].Cwd != l.base && ws[0].Cwd != base {
				t.Errorf("the pane is in %q, want %q", ws[0].Cwd, base)
			}
			l.rest()
			l.shot("opened")
		})
	}
}
