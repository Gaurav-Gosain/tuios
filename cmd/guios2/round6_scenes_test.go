//go:build linux || darwin

package main

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

type sceneFS struct {
	entries map[string][]proto.FSEntry
	bodies  map[string]string
}

func (f *sceneFS) Call(method string, params, out any) error {
	switch method {
	case "fs.list":
		p := params.(proto.FSListParams)
		*out.(*proto.FSList) = proto.FSList{Dir: p.Dir, Entries: f.entries[p.Dir]}
		return nil
	case "fs.read":
		p := params.(proto.FSReadParams)
		body, ok := f.bodies[p.Path]
		if !ok {
			return errors.New("file not found")
		}
		*out.(*proto.FSRead) = proto.FSRead{Data: []byte(body)}
		return nil
	}
	return errors.New("unsupported method")
}

func saveScenePNG(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	if dir == "" {
		return
	}
	for range 8 {
		tt.Advance(25 * time.Millisecond)
		tt.Frame()
	}
	saveStagePNG(t, dir, name, tt)
}

func TestRound6MorningTenScenes(t *testing.T) {
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	outDir := os.Getenv("GUIOS2_SCENES")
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

	p1 := proto.Pane{ID: "p1", Title: "router.go", Process: "nvim", Dir: "/src/rillmap", Status: proto.Idle, Git: &proto.GitInfo{Branch: "feat/tile-ttl", Files: 3}}
	p2 := proto.Pane{ID: "p2", Title: "go test ./...", Process: "go", Dir: "/src/rillmap", Status: proto.Idle}
	p3 := proto.Pane{ID: "p3", Title: "tile-cache", Process: "claude", Agent: "claude", Dir: "/src/rillmap", Status: proto.Working}
	p4 := proto.Pane{ID: "p4", Title: "dev-server", Process: "vite", Dir: "/src/rillmap", Status: proto.Idle}
	lay := &proto.Layout{
		Row: true, Ratio: 0.52,
		A: &proto.Layout{Row: false, Ratio: 0.56, A: &proto.Layout{Pane: "p1"}, B: &proto.Layout{Pane: "p2"}},
		B: &proto.Layout{Row: false, Ratio: 0.56, A: &proto.Layout{Pane: "p3"}, B: &proto.Layout{Pane: "p4"}},
	}
	a.st.Apply(&proto.State{
		Viewed: "s-rillmap",
		Sessions: []proto.Session{
			{
				ID: "s-rillmap", Name: "Rillmap", Project: "rillmap", Workspace: 1, Focus: "p1",
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Code", Panes: 4, PaneIDs: []string{"p1", "p2", "p3", "p4"}, Focus: "p1", Layout: lay},
					{N: 2, Name: "Bench", Panes: 1, PaneIDs: []string{"p5"}},
				},
				Panes:  []proto.Pane{p1, p2, p3, p4},
				Pane:   p1,
				Layout: lay,
			},
			{
				ID: "s-juniper", Name: "Juniper", Project: "juniper", Workspace: 1, Focus: "jp1",
				Workspaces: []proto.Workspace{{N: 1, Name: "Eval", Panes: 1, PaneIDs: []string{"jp1"}, Focus: "jp1", Layout: &proto.Layout{Pane: "jp1"}}},
				Panes:      []proto.Pane{{ID: "jp1", Title: "eval-runner", Process: "claude", Agent: "claude", Dir: "/srv/juniper", Status: proto.Waiting}},
				Pane:       proto.Pane{ID: "jp1", Title: "eval-runner", Process: "claude", Agent: "claude", Dir: "/srv/juniper", Status: proto.Waiting},
				Layout:     &proto.Layout{Pane: "jp1"},
			},
		},
	})

	a.hm.Reports.Set([]client.HostReport{
		{Host: "devbox", Status: client.HostUp, Sessions: 2, AgentsWorking: 1, RTTMillis: 14},
		{Host: "gpu-01", Status: client.HostUp, Sessions: 1, AgentsWorking: 1, RTTMillis: 28},
	})

	now := time.Now().Unix()
	rows := []agents.Row{
		{
			Key: "gpu-01/juniper/w1", Host: "gpu-01", Machine: "gpu-01", Session: "s-juniper", Window: "jp1", Workspace: 1,
			Name: "eval-runner", Harness: "claude", Group: appui.GroupNeeds, State: dc.AgentNeedsInput, StateAt: now - 140,
			Preview: "Run full 10k-sample evaluation benchmark on H100?",
			Item: &dc.AttentionItem{
				ID: "att-gpu-1", RequestID: "req-gpu-1", Host: "gpu-01", Session: "s-juniper", Window: "jp1",
				Name: "eval-runner", Kind: dc.AttentionApproval,
				Summary: "Allow Bash: python scripts/run_eval.py --samples 10000 --fp16",
				Options: []string{"once", "always", "deny"},
			},
		},
		{
			Key: "devbox/rillmap/w2", Host: "devbox", Machine: "devbox", Session: "s-rillmap", Window: "p2", Workspace: 1,
			Name: "migration-check", Harness: "codex", Group: appui.GroupNeeds, State: dc.AgentNeedsInput, StateAt: now - 310,
			Preview: "Approve schema migration index on tile_cache table?",
			Item: &dc.AttentionItem{
				ID: "att-dev-1", RequestID: "req-dev-1", Host: "devbox", Session: "s-rillmap", Window: "p2",
				Name: "migration-check", Kind: dc.AttentionApproval,
				Summary: "Allow Bash: go run ./cmd/migrate up --dry-run=false",
				Options: []string{"once", "deny"},
			},
		},
		{
			Key: "/s-rillmap/p3", Host: "", Machine: "This Mac", Session: "s-rillmap", Window: "p3", Workspace: 1,
			Name: "tile-cache", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: now - 45,
			Preview: "Updating LRU eviction TTL and running race detector...",
		},
		{
			Key: "devbox/rillmap/w4", Host: "devbox", Machine: "devbox", Session: "s-rillmap", Window: "w4", Workspace: 1,
			Name: "nightly-fuzz", Harness: "codex", Group: appui.GroupDone, State: "done", StateAt: now - 1800,
			Preview: "Finished 2.4M fuzz executions with zero crashes.",
		},
		{
			Key: "gpu-01/juniper/w2", Host: "gpu-01", Machine: "gpu-01", Session: "s-juniper", Window: "w2", Workspace: 1,
			Name: "quant-sweep", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: now - 210,
			Preview: "Measuring INT8 vs FP8 perplexity on validation split...",
		},
	}
	a.ag.Rows.Set(rows)
	a.ag.NeedsCount.Set(2)
	a.ag.Select(rows[2].Key)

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
	for range 5 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	paneText := map[string]string{
		"p1": "\x1b[34m 1\x1b[0m package tiles\r\n\x1b[34m 2\x1b[0m \r\n\x1b[34m 3\x1b[0m \x1b[35mconst\x1b[0m DefaultTTL = 30 * time.Minute\r\n\x1b[34m 4\x1b[0m \x1b[35mfunc\x1b[0m Route(key string) string { return \"/tiles/\" + key }\r\n",
		"p2": "\x1b[32m=== RUN\x1b[0m   TestTileCacheTTL\r\n\x1b[32m--- PASS:\x1b[0m TestTileCacheTTL (0.04s)\r\n\x1b[32mPASS\x1b[0m\tok  rillmap/pkg/tiles\t0.18s\r\n$ ",
		"p3": "\x1b[36mclaude\x1b[0m · working on tile-cache TTL eviction\r\n  \x1b[32m✓\x1b[0m Updated cache.go (+18 -4)\r\n  \x1b[33m●\x1b[0m Running go test -race ./pkg/tiles...\r\n",
		"p4": "\x1b[36mVITE v6.1\x1b[0m  ready in 142 ms\r\n  ➜  Local:   http://localhost:5173/\r\n  12:58:02 \x1b[32m200\x1b[0m GET /tiles/12/204/88.png 4ms\r\n",
	}
	for id, txt := range paneText {
		if ep := pipes[id]; ep != nil {
			_, _ = ep.in.Write([]byte(txt))
		}
	}
	for range 4 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}

	if !tt.HasText("Rillmap") || !tt.HasText("devbox") || !tt.HasText("gpu-01") {
		t.Fatalf("scene 1 missing expected 3-machine morning state: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "scene-01-morning-arrival.png", tt)

	if err := tt.Click("Inbox"); err != nil {
		t.Fatalf("scene 2 click Inbox: %v", err)
	}
	tt.Frame()
	if a.ag.Filter.Peek() != "needs" {
		t.Fatalf("scene 2: clicking Inbox set filter=%q, want needs", a.ag.Filter.Peek())
	}
	if a.ag.Selected.Peek() != "gpu-01/juniper/w1" {
		t.Fatalf("scene 2: clicking Inbox selected %q, want gpu-01/juniper/w1", a.ag.Selected.Peek())
	}
	if !tt.HasText("Showing: Needs you") || !tt.HasText("Open pane") {
		t.Fatalf("scene 2 missing filter indicator or Open pane button: %q", tt.Texts())
	}
	tt.Advance(agents.AskSettle)
	tt.Frame()
	saveScenePNG(t, outDir, "scene-02-inbox-triage.png", tt)

	if err := tt.Click("Show all agents"); err != nil {
		t.Fatalf("scene 3 clear filter: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Group by machine"); err != nil {
		t.Fatalf("scene 3 click Group by machine: %v", err)
	}
	tt.Frame()
	if a.ag.GroupBy.Peek() != "machine" {
		t.Fatalf("scene 3: GroupBy=%q, want machine", a.ag.GroupBy.Peek())
	}
	if !tt.HasText("Grouped by machine") {
		t.Fatalf("scene 3 missing Grouped by machine banner")
	}
	saveScenePNG(t, outDir, "scene-03-group-by-machine.png", tt)

	if err := tt.Click("Show agents on gpu-01"); err != nil {
		t.Fatalf("scene 4 click gpu-01 in sidebar: %v", err)
	}
	tt.Frame()
	if a.ag.Query.Peek() != "gpu-01" {
		t.Fatalf("scene 4: clicking gpu-01 set query=%q, want gpu-01", a.ag.Query.Peek())
	}
	saveScenePNG(t, outDir, "scene-04-machine-click-filter.png", tt)

	a.ag.Query.Set("")
	a.ag.GroupBy.Set("state")
	a.ag.OpenViewMode("board")
	tt.Frame()
	if !tt.HasText("Needs you") || !tt.HasText("Working") || !tt.HasText("Done") {
		t.Fatalf("scene 5 board columns missing: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "scene-05-agents-board-3machines.png", tt)

	a.ag.OpenViewMode("list")
	a.ag.Select("/s-rillmap/p3")
	tt.Frame()
	if err := tt.Click("Open pane"); err != nil {
		t.Fatalf("scene 6 click Open pane: %v", err)
	}
	tt.Frame()
	if a.mode.Peek() != "" {
		t.Fatalf("scene 6: Open pane left mode=%q, want empty stage", a.mode.Peek())
	}
	saveScenePNG(t, outDir, "scene-06-open-pane-and-code.png", tt)

	a.ag.Select("gpu-01/juniper/w1")
	a.openMode("agents")
	tt.Frame()
	if err := tt.Click("Review agent changes"); err != nil {
		t.Fatalf("scene 7 click Review from gpu-01 agent: %v", err)
	}
	rv := a.Review()
	stageWaitUntil(t, tt, 2*time.Second, "the remote review request to finish", func() bool {
		return !rv.Loading.Peek()
	})
	if rv.Host.Peek() != "gpu-01" {
		t.Fatalf("scene 7: Review host=%q, want gpu-01", rv.Host.Peek())
	}
	rv.Branch.Set("feat/fp16-eval")
	rv.ErrText.Set("")
	rv.Diff.Set(&review.Diff{
		Base: "HEAD",
		Files: []review.File{
			{
				Path: "scripts/run_eval.py", Status: "M", Added: 4, Removed: 1,
				Hunks: []review.Hunk{
					{
						Header: "@@ -40,6 +40,9 @@ def evaluate(model, samples):",
						Lines: []review.Line{
							{Op: " ", Old: 40, New: 40, Text: "def evaluate(model, samples):"},
							{Op: "-", Old: 41, Text: "    dtype = torch.float32"},
							{Op: "+", New: 41, Text: "    dtype = torch.float16 if args.fp16 else torch.float32"},
							{Op: "+", New: 42, Text: "    model = model.to(dtype=dtype, device='cuda')"},
							{Op: " ", Old: 42, New: 43, Text: "    return score_batch(model, samples)"},
						},
					},
				},
			},
		},
	})
	rv.SelectedFile.Set("scripts/run_eval.py")
	tt.Frame()
	if !tt.HasText("gpu-01") || !tt.HasText("scripts/run_eval.py") {
		t.Fatalf("scene 7 missing remote host pill or diff file: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "scene-07-remote-review.png", tt)

	fsLocal := &sceneFS{
		entries: map[string][]proto.FSEntry{"/src/rillmap": {{Name: "cache.go"}, {Name: "router.go"}}},
		bodies:  map[string]string{"/src/rillmap/cache.go": "package tiles\n\nconst DefaultTTL = 30 * time.Minute\n"},
	}
	fsGPU := &sceneFS{
		entries: map[string][]proto.FSEntry{"/srv/juniper": {{Name: "run_eval.py"}, {Name: "metrics.json"}}},
		bodies:  map[string]string{"/srv/juniper/run_eval.py": "import torch\n\ndef evaluate(model, samples):\n    return score_batch(model, samples)\n"},
	}
	fs := a.Files()
	a.openMode("files")
	fs.Machines.Set([]files.MachineSource{
		{Host: "", Label: "This Mac", Root: "/src/rillmap", DisplayRoot: "~/src/rillmap", FS: fsLocal},
		{Host: "devbox", Label: "devbox", Root: "/srv/rillmap", DisplayRoot: "devbox:/srv/rillmap", FS: fsLocal},
		{Host: "gpu-01", Label: "gpu-01", Root: "/srv/juniper", DisplayRoot: "gpu-01:/srv/juniper", FS: fsGPU},
	})
	fs.SelectMachine("gpu-01")
	fs.OpenFile("/srv/juniper/run_eval.py")
	for range 8 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("run_eval.py") || !tt.HasText("def evaluate") {
		t.Fatalf("scene 8 missing remote file list or content: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "scene-08-files-3machines.png", tt)

	a.openMode("")
	a.hm.Reports.Set([]client.HostReport{
		{Host: "devbox", Status: client.HostUp, Sessions: 2, AgentsWorking: 1, RTTMillis: 14},
		{Host: "gpu-01", Status: client.HostUnreachable, Detail: "Connection timed out after 10s"},
	})
	tt.Frame()
	if ep := pipes["jp1"]; ep != nil {
		_, _ = ep.in.Write([]byte("\x1b[36mclaude\x1b[0m · eval-runner on gpu-01\r\n  \x1b[33m?\x1b[0m Waiting for approval: python scripts/run_eval.py --samples 10000 --fp16\r\n  \x1b[31m!\x1b[0m Link to gpu-01 interrupted (reconnecting...)\r\n"))
	}
	for range 4 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Try again") {
		t.Fatalf("scene 9 missing Try again recovery button when gpu-01 drops: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "scene-09-host-drop-recovery.png", tt)

	a.hm.Reports.Set([]client.HostReport{
		{Host: "devbox", Status: client.HostUp, Sessions: 2, AgentsWorking: 1, RTTMillis: 14},
		{Host: "gpu-01", Status: client.HostUp, Sessions: 1, AgentsWorking: 1, RTTMillis: 28},
	})
	a.ch.palette.Show()
	tt.Frame()
	tt.Type("gpu")
	tt.Frame()
	if !tt.HasText("Agent: eval-runner") || !tt.HasText("Agent: quant-sweep") || !tt.HasText("Machine: gpu-01") {
		t.Fatalf("scene 10 palette did not surface gpu-01 agents and machine: %q", tt.Texts())
	}
	saveScenePNG(t, outDir, "scene-10-palette-jump.png", tt)
}
