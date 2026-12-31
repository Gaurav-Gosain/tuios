//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestRound7TerminalWithoutAgentsThenFirstAgent(t *testing.T) {
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	outDir := os.Getenv("GUIOS2_R7_FRAMES")
	set := settings.Default()
	lt, dt := term.Themes("", "")
	pipes := map[string]*echoPipe{}

	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
	})
	a.st.Conn.Set(store.Conn{Phase: store.Connected})

	p1 := proto.Pane{ID: "p1", Title: "main.go", Process: "nvim", Dir: "/src/notes", Status: proto.Idle}
	p2 := proto.Pane{ID: "p2", Title: "zsh", Process: "zsh", Dir: "/src/notes", Status: proto.Idle}
	lay := &proto.Layout{Row: true, Ratio: 0.55, A: &proto.Layout{Pane: "p1"}, B: &proto.Layout{Pane: "p2"}}
	a.st.Apply(&proto.State{
		Viewed: "s-notes",
		Sessions: []proto.Session{
			{
				ID: "s-notes", Name: "Notes", Project: "notes", Workspace: 1, Focus: "p1",
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Code", Panes: 2, PaneIDs: []string{"p1", "p2"}, Focus: "p1", Layout: lay},
					{N: 2, Name: "Logs", Panes: 1, PaneIDs: []string{"p3"}},
				},
				Panes:  []proto.Pane{p1, p2},
				Pane:   p1,
				Layout: lay,
			},
		},
	})

	slot.Register(slot.Terminal, func(p slot.Pane) {
		ep := newEchoPipe()
		pipes[p.ID] = ep
		tm, err := terminal.New(terminal.Options{
			Font: term.Font(set), Theme: lt, DarkTheme: dt, Conn: ep,
		})
		if err != nil {
			t.Fatalf("terminal.New(%s): %v", p.ID, err)
		}
		ui.OnCleanup(func() {
			_ = tm.Close()
			_ = ep.Close()
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			slot.Header(p)
			terminal.View(tm).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
		})
	})

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		a.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(func() {
		tt.Close()
		a.Detach()
	})
	tt.SetScale(2)
	for range 4 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if ep := pipes["p1"]; ep != nil {
		_, _ = ep.in.Write([]byte("\x1b[34m 1\x1b[0m package main\r\n\x1b[34m 2\x1b[0m \r\n\x1b[34m 3\x1b[0m \x1b[35mfunc\x1b[0m main() { println(\"ready\") }\r\n"))
	}
	if ep := pipes["p2"]; ep != nil {
		_, _ = ep.in.Write([]byte("$ go test ./...\r\n\x1b[32mok\x1b[0m  \tnotes/cmd/notes\t0.12s\r\n$ "))
	}
	for range 4 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}

	for _, absent := range []string{"Inbox", "Agents", "Review"} {
		if tt.HasText(absent) {
			t.Fatalf("terminal-only user without agents should not see %q in sidebar: %q", absent, tt.Texts())
		}
	}
	if !tt.HasText("Files") || !tt.HasText("Notes") {
		t.Fatalf("terminal-only sidebar missing Files or Notes: %q", tt.Texts())
	}
	filesRect, okF := tt.Find("Files")
	sessRect, okS := tt.Find("Sessions")
	if !okF || !okS || sessRect.Y-(filesRect.Y+filesRect.H) > 64 {
		t.Fatalf("empty nav rows still took vertical space: Files=%+v Sessions=%+v", filesRect, sessRect)
	}
	saveScenePNG(t, outDir, "r7-no-agents.png", tt)

	now := time.Now().Unix()
	a.ag.Rows.Set([]agents.Row{
		{
			Key: "/s-notes/p2", Host: "", Machine: "This Mac", Session: "s-notes", Window: "p2", Workspace: 1,
			Name: "claude", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: now - 5,
			Preview: "Inspecting main.go...",
		},
	})
	for range 8 {
		tt.Advance(25 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Agents") {
		t.Fatalf("Agents did not appear when first agent started: %q", tt.Texts())
	}
	if tt.HasText("Inbox") || tt.HasText("Review") {
		t.Fatalf("Inbox or Review appeared while nothing is in them: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "r7-first-agent-working.png", tt)

	p1Dirty := p1
	p1Dirty.Git = &proto.GitInfo{Branch: "main", Files: 2, Added: 14, Removed: 3}
	a.st.Apply(&proto.State{
		Viewed: "s-notes",
		Sessions: []proto.Session{
			{
				ID: "s-notes", Name: "Notes", Project: "notes", Workspace: 1, Focus: "p1",
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Code", Panes: 2, PaneIDs: []string{"p1", "p2"}, Focus: "p1", Layout: lay},
					{N: 2, Name: "Logs", Panes: 1, PaneIDs: []string{"p3"}},
				},
				Panes:  []proto.Pane{p1Dirty, {ID: "p2", Title: "claude", Process: "claude", Agent: "claude", Dir: "/src/notes", Status: proto.Waiting}},
				Pane:   p1Dirty,
				Layout: lay,
			},
		},
	})
	a.ag.Rows.Set([]agents.Row{
		{
			Key: "/s-notes/p2", Host: "", Machine: "This Mac", Session: "s-notes", Window: "p2", Workspace: 1,
			Name: "claude", Harness: "claude", Group: appui.GroupNeeds, State: dc.AgentNeedsInput, StateAt: now,
			Preview: "Run go test ./...?",
			Item: &dc.AttentionItem{
				ID: "att-1", RequestID: "req-1", Session: "s-notes", Window: "p2", Name: "claude",
				Kind: dc.AttentionApproval, Summary: "Allow Bash: go test ./...",
				Options: []string{"once", "always", "deny"},
			},
		},
	})
	a.ag.NeedsCount.Set(1)
	for range 8 {
		tt.Advance(25 * time.Millisecond)
		tt.Frame()
	}
	for _, present := range []string{"Inbox", "Agents", "Review"} {
		if !tt.HasText(present) {
			t.Fatalf("%q did not appear once content arrived: %q", present, tt.Texts())
		}
	}
	saveScenePNG(t, outDir, "r7-first-agent-needs.png", tt)
}

func TestRound7Point6PolishAndFolderPicker(t *testing.T) {
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})
	outDir := os.Getenv("GUIOS2_R7_FRAMES")

	root := t.TempDir()
	proj := filepath.Join(root, "rillmap")
	sub := filepath.Join(proj, "cmd")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	picked := ""
	asker := dialog.NewAsker()
	ttPick := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		asker.View()
	}, 900, 620, ui.TesterOptions{Dark: true})
	t.Cleanup(ttPick.Close)
	asker.Ask(dialog.Ask{
		Icon:       dialog.IconPlus,
		Title:      "Open project",
		Detail:     "Choose a folder to open a session there.",
		Action:     "Open",
		Value:      root,
		PickFolder: true,
		RunText:    func(dir string) { picked = dir },
	})
	ttPick.Frame()
	if !ttPick.HasText("rillmap") || !ttPick.HasText("Up") || !ttPick.HasText("Browse…") {
		t.Fatalf("folder picker missing entries or controls: %q", ttPick.Texts())
	}
	if err := ttPick.Click("Folder rillmap"); err != nil {
		t.Fatalf("click rillmap folder: %v", err)
	}
	ttPick.Frame()
	if !ttPick.HasText("cmd") {
		t.Fatalf("entering rillmap did not list cmd subfolder: %q", ttPick.Texts())
	}
	saveScenePNG(t, outDir, "r7-open-project-picker.png", ttPick)
	if err := ttPick.Click("Open"); err != nil {
		t.Fatalf("click Open: %v", err)
	}
	ttPick.Frame()
	if picked != proj {
		t.Fatalf("picked = %q, want %q", picked, proj)
	}

	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
	})
	a.st.Conn.Set(store.Conn{Phase: store.Connected})
	p1 := proto.Pane{ID: "p1", Title: "zsh", Process: "zsh", Dir: proj, Status: proto.Idle}
	a.st.Apply(&proto.State{
		Viewed: "s-rill",
		Sessions: []proto.Session{
			{
				ID: "s-rill", Name: "rillmap", Project: "rillmap", Workspace: 1, Focus: "p1",
				Panes: []proto.Pane{p1}, Pane: p1, Layout: &proto.Layout{Pane: "p1"},
			},
		},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		a.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(func() {
		tt.Close()
		a.Detach()
	})
	tt.Frame()
	if !tt.HasText("Split right") || !tt.HasText("Split down") {
		t.Fatalf("toolbar missing directional split labels: %q", tt.Texts())
	}
	texts := tt.Texts()
	inToolbar := false
	toolbarHits := 0
	for _, txt := range texts {
		if txt == "Settings" {
			inToolbar = true
			continue
		}
		if txt == "Split pane right" {
			break
		}
		if inToolbar && strings.EqualFold(strings.TrimSpace(txt), "rillmap") {
			toolbarHits++
		}
	}
	if toolbarHits != 1 {
		t.Fatalf("toolbar should show session folder name once, got %d in %q", toolbarHits, texts)
	}

	a.tools.sheet.Set("look")
	tt.Frame()
	if !tt.HasText("System ✓") {
		t.Fatalf("Choose a look did not mark current choice: %q", tt.Texts())
	}
	if err := tt.Click("Use dark"); err != nil {
		t.Fatalf("click Use dark: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Dark ✓") || tt.HasText("System ✓") {
		t.Fatalf("Choose a look did not move active mark to Dark: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "r7-choose-look.png", tt)

	a.tools.sheet.Set("note")
	tt.Frame()
	if tt.HasText("Close") || !tt.HasText("Not now") || !tt.HasText("Save") {
		t.Fatalf("Session note must use bottom Cancel/Save row like Rename: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "r7-session-note.png", tt)
	a.tools.sheet.Set("")
	tt.Frame()

	a.openMode("agents")
	a.ag.OpenViewMode("archive")
	tt.Frame()
	if tt.HasText("Mark all read") {
		t.Fatalf("empty Archive must hide Mark all read: %q", tt.Texts())
	}
}
