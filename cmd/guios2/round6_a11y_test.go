//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	setwin "github.com/Gaurav-Gosain/tuios/cmd/guios2/settings"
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

func isInteractiveRole(r ui.AccessRole) bool {
	switch r {
	case ui.RoleButton, ui.RoleToggleButton, ui.RoleMenuButton,
		ui.RoleCheckBox, ui.RoleSwitch, ui.RoleRadio,
		ui.RoleTextField, ui.RoleComboBox,
		ui.RoleTab, ui.RoleSlider, ui.RoleLink, ui.RoleMenuItem:
		return true
	}
	return false
}

func auditAccessTree(tt *ui.Tester, screen string) (unlabeled []string, unfocusable []string, total int) {
	for _, a := range tt.AccessAll() {
		if !isInteractiveRole(a.Role) || a.Disabled || a.Offscreen {
			continue
		}
		if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
			continue
		}
		total++
		if strings.TrimSpace(a.Name) == "" {
			unlabeled = append(unlabeled, fmt.Sprintf("%s role=%v bounds=(%.0f,%.0f %.0fx%.0f)", screen, a.Role, a.Bounds.X, a.Bounds.Y, a.Bounds.W, a.Bounds.H))
		}
		if !a.Focusable {
			unfocusable = append(unfocusable, fmt.Sprintf("%s role=%v name=%q bounds=(%.0f,%.0f)", screen, a.Role, a.Name, a.Bounds.X, a.Bounds.Y))
		}
	}
	return unlabeled, unfocusable, total
}

func buildA11yApp(t *testing.T, opts ui.TesterOptions) (*app, *ui.Tester) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})
	set := settings.Default()
	lt, dt := term.Themes("", "")
	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
	})
	a.st.Conn.Set(store.Conn{Phase: store.Connected})

	p1 := proto.Pane{ID: "p1", Title: "router.go", Process: "nvim", Dir: "/src/rillmap", Status: proto.Idle, Git: &proto.GitInfo{Branch: "feat/a11y", Files: 1}}
	p2 := proto.Pane{ID: "p2", Title: "tile-cache", Process: "claude", Agent: "claude", Dir: "/src/rillmap", Status: proto.Working}
	lay := &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "p1"}, B: &proto.Layout{Pane: "p2"}}
	a.st.Apply(&proto.State{
		Viewed: "s-rillmap",
		Sessions: []proto.Session{
			{
				ID: "s-rillmap", Name: "Rillmap", Project: "rillmap", Workspace: 1, Focus: "p1",
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Code", Panes: 2, PaneIDs: []string{"p1", "p2"}, Focus: "p1", Layout: lay},
					{N: 2, Name: "Bench", Panes: 1, PaneIDs: []string{"p3"}},
				},
				Panes:  []proto.Pane{p1, p2},
				Pane:   p1,
				Layout: lay,
			},
		},
	})
	a.hm.Reports.Set([]client.HostReport{
		{Host: "devbox", Status: client.HostUp, Sessions: 2, RTTMillis: 14},
		{Host: "gpu-01", Status: client.HostUnreachable, Detail: "Connection timed out"},
	})
	now := time.Now().Unix()
	rows := []agents.Row{
		{
			Key: "gpu-01/juniper/w1", Host: "gpu-01", Machine: "gpu-01", Session: "s-rillmap", Window: "p2", Workspace: 1,
			Name: "eval-runner", Harness: "claude", Group: appui.GroupNeeds, State: dc.AgentNeedsInput, StateAt: now - 140,
			Preview: "Run full 10k-sample evaluation benchmark?",
			Item: &dc.AttentionItem{
				ID: "att-1", RequestID: "req-1", Host: "gpu-01", Session: "s-rillmap", Window: "p2",
				Name: "eval-runner", Kind: dc.AttentionApproval,
				Summary: "Allow Bash: python scripts/run_eval.py --samples 10000",
				Options: []string{"once", "always", "deny"},
			},
		},
		{
			Key: "/s-rillmap/p2", Host: "", Machine: "This Mac", Session: "s-rillmap", Window: "p2", Workspace: 1,
			Name: "tile-cache", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: now - 30,
			Preview: "Updating LRU eviction TTL...",
		},
	}
	a.ag.Rows.Set(rows)
	a.ag.NeedsCount.Set(1)
	a.ag.Select(rows[0].Key)

	slot.Register(slot.Terminal, func(p slot.Pane) {
		ep := newEchoPipe()
		tm, err := terminal.New(terminal.Options{Font: term.Font(set), Theme: lt, DarkTheme: dt, Conn: ep})
		if err != nil {
			t.Fatalf("terminal.New: %v", err)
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
	}, 1440, 900, opts)
	t.Cleanup(func() {
		tt.Close()
		a.Detach()
	})
	tt.UseScreenReader()
	for range 3 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	return a, tt
}

func TestRound6A11yAuditNamesAndFocusable(t *testing.T) {
	a, tt := buildA11yApp(t, ui.TesterOptions{Dark: true, ReduceMotion: true})

	var allUnlabeled, allUnfocusable []string
	totalControls := 0
	check := func(name string) {
		tt.Frame()
		ul, uf, n := auditAccessTree(tt, name)
		totalControls += n
		allUnlabeled = append(allUnlabeled, ul...)
		allUnfocusable = append(allUnfocusable, uf...)
	}

	check("stage")

	a.openMode("agents")
	check("agents-list")

	a.ag.OpenViewMode("board")
	check("agents-board")

	a.ag.OpenViewMode("list")
	a.openMode("review")
	rv := a.Review()
	rv.Branch.Set("feat/a11y")
	rv.Loading.Set(false)
	rv.ErrText.Set("")
	rv.Diff.Set(&review.Diff{
		Base: "HEAD",
		Files: []review.File{{
			Path: "cache.go", Status: "M", Added: 2, Removed: 1,
			Hunks: []review.Hunk{{
				Header: "@@ -1,3 +1,4 @@",
				Lines: []review.Line{
					{Op: " ", Old: 1, New: 1, Text: "package tiles"},
					{Op: "-", Old: 2, Text: "const ttl = 10"},
					{Op: "+", New: 2, Text: "const ttl = 30"},
				},
			}},
		}},
	})
	rv.SelectedFile.Set("cache.go")
	check("review")

	a.openMode("files")
	fsLocal := &sceneFS{
		entries: map[string][]proto.FSEntry{"/src/rillmap": {{Name: "cache.go"}, {Name: "router.go"}}},
		bodies:  map[string]string{"/src/rillmap/cache.go": "package tiles\n\nconst DefaultTTL = 30\n"},
	}
	fs := a.Files()
	fs.Machines.Set([]files.MachineSource{
		{Host: "", Label: "This Mac", Root: "/src/rillmap", DisplayRoot: "~/src/rillmap", FS: fsLocal},
		{Host: "devbox", Label: "devbox", Root: "/srv/rillmap", DisplayRoot: "devbox:/srv/rillmap", FS: fsLocal},
	})
	fs.SelectMachine("")
	fs.OpenFile("/src/rillmap/cache.go")
	for range 5 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
	}
	check("files")

	a.openMode("preview")
	check("preview")

	a.openMode("")
	a.ch.palette.Show()
	check("palette")
	a.ch.palette.Open.Set(false)

	a.openNavigator("")
	check("navigator")
	a.closeTopPopup()

	a.ch.spawn.Show()
	check("spawn")
	a.ch.spawn.Open.Set(false)

	sw := setwin.New(setwin.Deps{
		Settings:   a.pr.Settings,
		Save:       func(settings.Settings) error { return nil },
		Service:    func() string { return "Running" },
		AtLogin:    func() bool { return false },
		LoadConfig: func() (*config.UserConfig, error) { return config.DefaultConfig(), nil },
		Notify:     func(string) {},
	})
	stt := ui.NewTesterWith(func() {
		theme.Apply()
		sw.View()
	}, 960, 680, ui.TesterOptions{Dark: true, ReduceMotion: true})
	t.Cleanup(stt.Close)
	stt.UseScreenReader()
	stt.Frame()
	ul, uf, n := auditAccessTree(stt, "settings")
	totalControls += n
	allUnlabeled = append(allUnlabeled, ul...)
	allUnfocusable = append(allUnfocusable, uf...)

	t.Logf("audited %d interactive controls across 10 screens: %d unlabeled, %d unfocusable", totalControls, len(allUnlabeled), len(allUnfocusable))
	if len(allUnlabeled) > 0 {
		t.Errorf("unlabeled controls (%d):\n%s", len(allUnlabeled), strings.Join(allUnlabeled, "\n"))
	}
	if len(allUnfocusable) > 0 {
		t.Errorf("unfocusable controls (%d):\n%s", len(allUnfocusable), strings.Join(allUnfocusable, "\n"))
	}
}

func TestRound6A11yKeyboardFocusRingAndReduceMotion(t *testing.T) {
	a, tt := buildA11yApp(t, ui.TesterOptions{Dark: true, ReduceMotion: true})

	a.openMode("agents")
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("ReduceMotion=true still requested animation frames after opening Agents")
	}
	a.sh.SidebarShown.Set(false)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("ReduceMotion=true still requested animation frames after folding Sidebar")
	}
	a.sh.SidebarShown.Set(true)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("ReduceMotion=true still requested animation frames after unfolding Sidebar")
	}
	a.openMode("")
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("ReduceMotion=true still requested animation frames after returning to Stage")
	}

	a.ch.palette.Show()
	tt.Frame()
	palBefore, ok := tt.AccessNamed("Close")
	if !ok {
		t.Fatalf("Palette Close button not found on frame 1 under ReduceMotion=true")
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	palAfter, _ := tt.AccessNamed("Close")
	if palBefore.Bounds != palAfter.Bounds {
		t.Fatalf("ReduceMotion=true Palette moved between frame 1 (%+v) and 250ms (%+v)", palBefore.Bounds, palAfter.Bounds)
	}
	a.ch.palette.Open.Set(false)
	tt.Frame()

	unfocusedImg := tt.Image()
	seen := map[string]bool{}
	var firstFocused ui.AccessInfo
	for range 25 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		for _, node := range tt.AccessAll() {
			if node.Focused && node.Name != "" {
				seen[node.Name] = true
				if firstFocused.Name == "" && node.Role == ui.RoleButton {
					firstFocused = node
				}
			}
		}
	}
	if len(seen) < 12 {
		t.Fatalf("Tab traversal visited only %d named controls (%v), want >= 12", len(seen), seen)
	}
	if err := tt.Focus("Inbox"); err != nil {
		t.Fatalf("Focus Inbox: %v", err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	var focusedBtn ui.AccessInfo
	for _, node := range tt.AccessAll() {
		if node.Focused {
			focusedBtn = node
			break
		}
	}
	if focusedBtn.Name == "" {
		t.Fatalf("no focused control after Tab from Inbox")
	}
	focusedImg := tt.Image()
	diffPixels := 0
	x0 := max(0, int(focusedBtn.Bounds.X)-4)
	y0 := max(0, int(focusedBtn.Bounds.Y)-4)
	x1 := min(focusedImg.Bounds().Max.X, int(focusedBtn.Bounds.X+focusedBtn.Bounds.W)+4)
	y1 := min(focusedImg.Bounds().Max.Y, int(focusedBtn.Bounds.Y+focusedBtn.Bounds.H)+4)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if focusedImg.RGBAAt(x, y) != unfocusedImg.RGBAAt(x, y) {
				diffPixels++
			}
		}
	}
	if diffPixels < 40 {
		t.Fatalf("focused control %q showed only %d changed ring pixels around bounds %+v", focusedBtn.Name, diffPixels, focusedBtn.Bounds)
	}
	if outDir := os.Getenv("GUIOS2_A11Y_150"); outDir != "" {
		tt.SetScale(2)
		tt.Frame()
		saveStagePNG(t, outDir, "a11y-focus-ring.png", tt)
	}
	t.Logf("Tab traversal visited %d distinct named controls; focus ring on %q changed %d perimeter pixels", len(seen), focusedBtn.Name, diffPixels)
}

func TestRound6A11yScale150(t *testing.T) {
	outDir := os.Getenv("GUIOS2_A11Y_150")
	a, tt := buildA11yApp(t, ui.TesterOptions{Dark: true, ReduceMotion: true})
	tt.SetScale(2)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.5})
	tt.Frame()

	if z := a.uiCtx.Zoom(); z < 1.45 || z > 1.55 {
		t.Fatalf("TextScale 1.5 did not scale window zoom: got %.2f, want ~1.50", z)
	}

	checkVisible := func(screen string, names ...string) {
		tt.Frame()
		for _, name := range names {
			info, ok := tt.AccessNamed(name)
			if !ok {
				t.Errorf("%s at 150%%: missing %q", screen, name)
				continue
			}
			if info.Offscreen || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
				t.Errorf("%s at 150%%: %q is offscreen or zero-sized (%+v)", screen, name, info.Bounds)
			}
		}
	}

	checkVisible("stage", "Inbox", "Agents", "Files", "Review", "Split down")
	saveScenePNG(t, outDir, "a11y-150-stage.png", tt)

	a.openMode("agents")
	tt.Advance(agents.AskSettle)
	checkVisible("agents", "New agent", "Open pane", "Review agent changes", "Artifacts", "Allow once")
	saveScenePNG(t, outDir, "a11y-150-agents.png", tt)

	a.openMode("review")
	for range 6 {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	rv := a.Review()
	rv.Branch.Set("feat/a11y")
	rv.Host.Set("gpu-01")
	rv.Loading.Set(false)
	rv.ErrText.Set("")
	rv.Diff.Set(&review.Diff{
		Base: "HEAD",
		Files: []review.File{{
			Path: "scripts/run_eval.py", Status: "M", Added: 2, Removed: 1,
			Hunks: []review.Hunk{{
				Header: "@@ -40,3 +40,4 @@",
				Lines: []review.Line{
					{Op: " ", Old: 40, New: 40, Text: "def evaluate(model, samples):"},
					{Op: "-", Old: 41, Text: "    dtype = torch.float32"},
					{Op: "+", New: 41, Text: "    dtype = torch.float16"},
				},
			}},
		}},
	})
	rv.SelectedFile.Set("scripts/run_eval.py")
	checkVisible("review", "Stage file", "Ship", "Show panes")
	saveScenePNG(t, outDir, "a11y-150-review.png", tt)

	a.openMode("")
	a.ch.palette.Show()
	tt.Type("gpu")
	checkVisible("palette", "Agent: eval-runner")
	saveScenePNG(t, outDir, "a11y-150-palette.png", tt)
	a.ch.palette.Open.Set(false)

	sw := setwin.New(setwin.Deps{
		Settings:   a.pr.Settings,
		Save:       func(settings.Settings) error { return nil },
		Service:    func() string { return "Running" },
		AtLogin:    func() bool { return false },
		LoadConfig: func() (*config.UserConfig, error) { return config.DefaultConfig(), nil },
		Notify:     func(string) {},
	})
	stt := ui.NewTesterWith(func() {
		theme.Apply()
		sw.View()
	}, 1020, 720, ui.TesterOptions{Dark: true, ReduceMotion: true})
	t.Cleanup(stt.Close)
	stt.SetScale(2)
	stt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.5})
	stt.Frame()
	saveScenePNG(t, outDir, "a11y-150-settings.png", stt)
}
