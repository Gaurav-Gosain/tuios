//go:build linux || darwin

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/changes"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	setwin "github.com/Gaurav-Gosain/tuios/cmd/guios2/settings"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/start"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Rillmap",
		"GIT_AUTHOR_EMAIL=dev@rillmap.example",
		"GIT_COMMITTER_NAME=Rillmap",
		"GIT_COMMITTER_EMAIL=dev@rillmap.example",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}

func makeLakePNG() []byte {
	w, h := 480, 260
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			t := float64(y) / float64(h)
			r := uint8(34 + 90*t)
			g := uint8(28 + 45*t)
			b := uint8(74 + 110*(1-t))
			if y > h*62/100 {
				r, g, b = uint8(32+40*t), uint8(30+30*t), uint8(82+50*t)
			}
			dx, dy := x-w/2, y-h*42/100
			if dx*dx+dy*dy < 36*36 {
				r, g, b = 250, 224, 160
			}
			img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func buildStage2RillmapRepo(t *testing.T, dir string) {
	t.Helper()
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("README.md", []byte("# Rillmap\n\nVector tile server for offline topo maps.\n\n## Tile cache\n\n- Tiles expire on read after `ttl`.\n- Default cache limit is `1h`.\n- Run `go test ./internal/tiles` before shipping.\n"))
	mustWrite("silver-lake.png", makeLakePNG())
	var bigLog strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&bigLog, "14:32:%02d GET /tiles/12/%d/%d.png 200 %d ms\n", i%60, i, i%16, 1+i%9)
	}
	mustWrite("large.log", []byte(bigLog.String()))

	oldCache := `package tiles

import (
	"sync"
	"time"
)

type Key string
type Tile []byte

type entry struct {
	tile    Tile
	savedAt time.Time
	ttl     time.Duration
}

type Cache struct {
	mu    sync.RWMutex
	tiles map[Key]entry
	size  int
}

func (c *Cache) Size() int {
	return c.size
}

func (c *Cache) Get(key Key) (Tile, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	item, ok := c.tiles[key]
	if !ok {
		return nil, false
	}
	return item.tile, true
}
`
	oldServe := `package rill

import "net/http"

func handleTile(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Path
	if key == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}
`
	mustWrite("internal/tiles/cache.go", []byte(oldCache))
	mustWrite("cmd/rill/serve.go", []byte(oldServe))

	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "init rillmap")
	runGit(t, dir, "checkout", "-b", "tile-cache")

	newCache := `package tiles

import (
	"sync"
	"time"
)

type Key string
type Tile []byte

type entry struct {
	tile    Tile
	savedAt time.Time
	ttl     time.Duration
}

type Cache struct {
	mu    sync.RWMutex
	tiles map[Key]entry
	size  int
}

func (c *Cache) Size() int {
	return c.size
}

func (item entry) expired(now time.Time) bool {
	if item.ttl == 0 {
		return false
	}
	return now.Sub(item.savedAt) > item.ttl
}

func (c *Cache) Get(key Key, now time.Time) (Tile, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	item, ok := c.tiles[key]
	if !ok || item.expired(now) {
		return nil, false
	}
	return item.tile, true
}
`
	newTest := `package tiles

import (
	"testing"
	"time"
)

func TestCacheExpiry(t *testing.T) {
	now := time.Unix(1700000000, 0)
	e := entry{savedAt: now, ttl: time.Hour}
	if e.expired(now.Add(30 * time.Minute)) {
		t.Fatal("expired too early")
	}
	if !e.expired(now.Add(2 * time.Hour)) {
		t.Fatal("did not expire")
	}
}
`
	newServe := `package rill

import (
	"net/http"
	"time"
)

func handleTile(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Path
	if key == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_ = time.Now()
	w.WriteHeader(http.StatusOK)
}
`
	mustWrite("internal/tiles/cache.go", []byte(newCache))
	mustWrite("internal/tiles/cache_test.go", []byte(newTest))
	mustWrite("cmd/rill/serve.go", []byte(newServe))
}

func copyStage2RefDrawings(t *testing.T, outDir string) {
	t.Helper()
	if outDir == "" {
		return
	}
	copyRefDrawings(t, outDir)
	root, err := filepath.Abs("../..")
	if err != nil {
		return
	}
	data, err := os.ReadFile(filepath.Join(root, "out/brief/iris/review.png"))
	if err == nil {
		_ = os.WriteFile(filepath.Join(outDir, "ref-iris-review.png"), data, 0o644)
	}
}

type daemonFSAdapter struct {
	cl *client.Client
}

func (a *daemonFSAdapter) Call(method string, params, out any) error {
	return a.cl.Call(method, params, out)
}

func TestStage2RealDaemonEndToEndAndRenders(t *testing.T) {
	outDir := os.Getenv("GUIOS2_STAGE2_OUT")
	uiFamily := registerStageFonts(t)
	hubSock, farSock, fakeHome := startStageDaemons(t)

	rillDir := filepath.Join(fakeHome, "rillmap")
	inkbayDir := filepath.Join(fakeHome, "inkbay")
	veloraDir := filepath.Join(fakeHome, "velora")
	juniperDir := filepath.Join(fakeHome, "juniper")
	buildStage2RillmapRepo(t, rillDir)
	makeFakeRepo(t, inkbayDir, "main")
	makeFakeRepo(t, veloraDir, "render-pass")
	makeFakeRepo(t, juniperDir, "vector-idx")
	if err := os.WriteFile(filepath.Join(juniperDir, "index.meta"), []byte("schema=4\nvectors=42000\nstatus=ready\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	hubVC := dialVC(t, hubSock)
	farVC := dialVC(t, farSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session Rillmap: %v", err)
	}
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Inkbay", "cwd": inkbayDir}); err != nil {
		t.Fatalf("new-session Inkbay: %v", err)
	}
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Velora", "cwd": veloraDir}); err != nil {
		t.Fatalf("new-session Velora: %v", err)
	}
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Rillmap", "accent": "#b8a1f5"})
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Inkbay", "accent": "#4cc9b0"})
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Velora", "accent": "#f472b6"})
	_ = newDaemonWindow(t, hubVC, "Inkbay", "Tests", inkbayDir, `printf 'inkbay ready\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Velora", "Renderer", veloraDir, `printf 'velora\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Velora", "Shaders", veloraDir, `printf 'shaders\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Velora", "Logs", veloraDir, `printf 'logs\n'; sleep 60`, 1)

	rawWins, _ := hubVC.Call("list-windows", map[string]any{"session": "Rillmap"})
	var initWins struct {
		Windows []struct {
			ID string `json:"window_id"`
		} `json:"windows"`
	}
	_ = json.Unmarshal(rawWins, &initWins)
	wShell := newDaemonWindow(t, hubVC, "Rillmap", "Shell", rillDir, `printf '\033[38;5;141m~/rillmap\033[0m \033[38;5;244mtile-cache\033[0m\n\033[38;5;114m❯\033[0m '; sleep 60`, 1)
	for _, old := range initWins.Windows {
		_, _ = hubVC.Call("close-window", map[string]any{"session": "Rillmap", "window": old.ID})
	}
	wTests := newDaemonWindow(t, hubVC, "Rillmap", "Tests", rillDir, `printf 'Watching 12 files\n'; sleep 60`, 1)
	wServer := newDaemonWindow(t, hubVC, "Rillmap", "Server", rillDir, `printf 'Ready http://localhost:4040\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Rillmap", "Preview", rillDir, `printf 'Preview\n'; sleep 60`, 2)
	_, _ = hubVC.Call("set-workspace-name", map[string]any{"session": "Rillmap", "workspace": 1, "name": "Build"})
	_, _ = hubVC.Call("set-workspace-name", map[string]any{"session": "Rillmap", "workspace": 2, "name": "Preview"})
	_, _ = hubVC.Call("select-workspace", map[string]any{"session": "Rillmap", "workspace": 1})
	_, _ = hubVC.Call("focus-window", map[string]any{"session": "Rillmap", "window": wShell})

	if _, err := farVC.Call("new-session", map[string]any{"name": "Juniper", "cwd": juniperDir}); err != nil {
		t.Fatalf("far new-session: %v", err)
	}
	farWin := newDaemonWindow(t, farVC, "Juniper", "Index builder", juniperDir, `printf 'Building index...\n'; sleep 60`, 1)

	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	var uiCtx *ui.Context
	post := func(fn func()) {
		if uiCtx != nil {
			uiCtx.Post(fn)
		} else {
			fn()
		}
	}
	st := store.New(cl)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	cl.OnEvent(func(m proto.Message) { post(func() { st.Event(m) }) })

	cfg := config.DefaultConfig()
	set := settings.Default()
	set.FontFamily = "JetBrainsMono Nerd Font Mono"
	setSig := ui.NewSignalFunc(set, func(a, b settings.Settings) bool { return false })

	ag := agents.New("This Mac", post)
	ag.MonoFont = "JetBrainsMono Nerd Font Mono"
	ag.ChangesCount.Set(3)
	t.Cleanup(ag.Close)

	var openedInPane []string
	var copiedBetween [][3]string
	filesScreen := files.NewScreen(files.ScreenOptions{
		LocalName: "This Mac",
		MonoFont:  "JetBrainsMono Nerd Font Mono",
		OnOpenInPane: func(host, p string) error {
			post(func() {
				openedInPane = append(openedInPane, host+":"+p)
				st.Split("Rillmap", wShell, "right")
			})
			return nil
		},
		OnCopy: func(from, src, to string) {
			copiedBetween = append(copiedBetween, [3]string{from, src, to})
		},
	})
	localFS := &daemonFSAdapter{cl: cl}
	remoteFS := &daemonFSAdapter{cl: cl}
	filesScreen.Machines.Set([]files.MachineSource{
		{Host: "", Label: "This Mac", Root: rillDir, DisplayRoot: "~/rillmap", FS: localFS, Git: true},
		{Host: "juniper-lab", Label: "juniper-lab", Root: juniperDir, DisplayRoot: "~/juniper", FS: remoteFS},
	})

	var sentReviewMsgs []string
	reviewScreen := changes.NewReviewScreen(changes.ReviewOptions{
		MonoFont: "JetBrainsMono Nerd Font Mono",
		OnSendNotes: func(_ string, msg string, _ []review.Note) error {
			sentReviewMsgs = append(sentReviewMsgs, msg)
			_, _ = hubVC.Call("send-text", map[string]any{"session": "Rillmap", "window": wTests, "text": msg})
			return nil
		},
	})

	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	pal.OS = "darwin"
	stScreen := start.New(start.Deps{Reg: reg, Config: func() *config.UserConfig { return cfg }, OS: "darwin"})
	panes := term.NewPanes(client.Local{NoStart: true}, set, nil)
	panes.SetThemes(term.Themes("", ""))
	panes.Gone = func(id string) bool { return st.Pane(id) == nil }
	t.Cleanup(func() {
		for _, sid := range st.Sessions.Peek() {
			if ss := st.Session(sid); ss != nil {
				for _, pid := range ss.Panes.Peek() {
					panes.Forget(pid)
				}
			}
		}
	})
	slot.Register(slot.Terminal, panes.Slot)
	t.Cleanup(func() { slot.Register(slot.Terminal, nil) })

	metrics := ui.NewSignalFunc(sidebar.MetricsSample{
		CPUPercent: 12,
		RAMGB:      6.4,
		CPUCurve:   []float32{0.25, 0.30, 0.42, 0.35, 0.28, 0.50, 0.38, 0.65, 0.52, 0.40, 0.58, 0.46},
		RAMCurve:   []float32{0.58, 0.60, 0.62, 0.61, 0.64, 0.63, 0.66, 0.65, 0.68, 0.67, 0.70, 0.69},
	}, nil)
	hm := hosts.NewModel()
	openMode := func(m string) {
		ag.Open.Set(m == "agents")
		filesScreen.Open.Set(m == "files")
		reviewScreen.Open.Set(m == "review")
	}
	sb := sidebar.New(st, sidebar.Options{
		Machine:           "This Mac",
		Search:            pal.Show,
		Inbox:             func() { openMode("agents") },
		InboxCount:        ag.NeedsCount,
		Agents:            func() { openMode("agents") },
		AgentsOpen:        ag.Open,
		Files:             func() { openMode("files") },
		FilesOpen:         filesScreen.Open,
		Review:            func() { openMode("review") },
		ReviewOpen:        reviewScreen.Open,
		ReviewCount:       ui.NewMemo(reviewScreen.ChangedCount),
		ShowWorkspaceMaps: true,
		Metrics:           metrics,
		Hosts:             hm,
		OnCopyFile: func(from, src, to string) {
			copiedBetween = append(copiedBetween, [3]string{from, src, to})
		},
		Key: func(a string) string {
			if a == "palette.open" {
				return actions.ChordFor("mod+shift+p", "darwin")
			}
			return ""
		},
	})
	sh := shell.New(st, shell.Options{
		Sidebar:    sb.View,
		Empty:      stScreen.Screen,
		Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
		ModeActive: func() bool {
			return ag.Open.Get() || filesScreen.Open.Get() || reviewScreen.Open.Get()
		},
		ModeTopBar: func() {
			switch {
			case filesScreen.Open.Get():
				filesScreen.TopBar(st)
			case reviewScreen.Open.Get():
				reviewScreen.TopBar(st)
			default:
				ag.TopBar(st)
			}
		},
		ModeView: func() {
			switch {
			case filesScreen.Open.Get():
				filesScreen.View()
			case reviewScreen.Open.Get():
				reviewScreen.View()
			default:
				ag.View()
			}
		},
		StageActions:      true,
		ShowTrafficLights: true,
	})
	_ = actions.NewHandlers(reg, actions.Deps{
		Store: st, Sidebar: sh.SidebarShown, Settings: setSig, Config: func() *config.UserConfig { return cfg },
		Palette: pal.Show, Post: post,
	})

	tt := ui.NewTesterWith(func() {
		uiCtx = ui.Current()
		uiCtx.Root().Style(s.Font(uiFamily))
		sh.View()
		pal.View()
		hm.Attach(uiCtx, cl)
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.SetScale(2)
	tt.Frame()
	ag.AttachLocal(hubSock)
	cl.Go("subscribe", nil, nil)

	localAsk := askRemoteOrLocal(t, hubSock, "Rillmap", wTests, "When should a tile expire?", []string{"15 minutes", "1 hour", "1 day"})
	remoteAsk := askRemoteOrLocal(t, farSock, "Juniper", farWin, "Rebuild the vector index?", []string{"Keep current", "Rebuild now"})
	_ = wServer

	stageWaitUntil(t, tt, 10*time.Second, "daemons live with sessions and agents", func() bool {
		ag.RefreshNow()
		tt.Frame()
		return tt.HasText("Rillmap") && tt.HasText("juniper-lab") && ag.NeedsCount.Peek() >= 2
	})
	tt.Advance(250 * time.Millisecond)

	openMode("files")
	tt.Advance(250 * time.Millisecond)
	stageWaitUntil(t, tt, 6*time.Second, "Files tree loaded", func() bool {
		return tt.HasText("README.md") && tt.HasText("silver-lake.png") && tt.HasText("large.log")
	})

	filesScreen.OpenFile(filepath.Join(rillDir, "internal/tiles/cache.go"))
	stageWaitUntil(t, tt, 6*time.Second, "Files code preview loaded", func() bool {
		return tt.HasText("func (item entry) expired")
	})
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "files-dark.png", tt)

	tt.SetDark(false)
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "files-light.png", tt)
	tt.SetDark(true)
	tt.Advance(250 * time.Millisecond)

	filesScreen.OpenFile(filepath.Join(rillDir, "README.md"))
	stageWaitUntil(t, tt, 6*time.Second, "Files Markdown preview loaded", func() bool {
		return tt.HasText("Vector tile server for offline topo maps.")
	})
	saveStagePNG(t, outDir, "files-markdown.png", tt)

	filesScreen.OpenFile(filepath.Join(rillDir, "silver-lake.png"))
	stageWaitUntil(t, tt, 6*time.Second, "Files image preview loaded", func() bool {
		return tt.HasText("480 × 260 px")
	})
	saveStagePNG(t, outDir, "files-image.png", tt)

	filesScreen.OpenFile(filepath.Join(rillDir, "large.log"))
	stageWaitUntil(t, tt, 6*time.Second, "Files 5000-line preview loaded", func() bool {
		return tt.HasText("14:32:01 GET /tiles/12/1/1.png")
	})

	if err := tt.Click("Open in pane"); err != nil {
		t.Fatalf("click Open in pane: %v", err)
	}
	stageWaitUntil(t, tt, 4*time.Second, "Open in pane confirmed", func() bool {
		return len(openedInPane) == 1 && tt.HasText("Opened large.log in a pane.")
	})

	fromRect, ok1 := tt.Find("README.md")
	toRect, ok2 := tt.Find("juniper-lab")
	if !ok1 || !ok2 {
		t.Fatalf("missing drag endpoints: README=%v juniper=%v", ok1, ok2)
	}
	tt.Drag(fromRect.Center(), toRect.Center())
	tt.MoveTo(ui.Point{X: 720, Y: 20})
	tt.Frame()
	if len(copiedBetween) != 1 || copiedBetween[0][2] != "juniper-lab" {
		t.Fatalf("drag copy between machines failed: %v", copiedBetween)
	}

	filesScreen.SelectMachine("juniper-lab")
	stageWaitUntil(t, tt, 6*time.Second, "Remote machine files listed", func() bool {
		return tt.HasText("index.meta")
	})
	filesScreen.OpenFile(filepath.Join(juniperDir, "index.meta"))
	stageWaitUntil(t, tt, 6*time.Second, "Remote file previewed", func() bool {
		return tt.HasText("vectors=42000")
	})
	saveStagePNG(t, outDir, "files-remote.png", tt)

	openMode("review")
	tt.Frame()
	if ss := st.Session(st.Selected.Peek()); ss != nil {
		if sd := ss.Data.Peek(); sd.Git != nil {
			reviewScreen.Branch.Set(sd.Git.Branch)
		}
	}
	if row, ok := ag.FindAgentForSession("", "Rillmap"); ok {
		reviewScreen.AgentName.Set(row.Name)
	}
	reviewScreen.Load(rillDir, "main")
	stageWaitUntil(t, tt, 8*time.Second, "Review diff loaded from real git repo", func() bool {
		return tt.HasText("3 changed files") && tt.HasText("cache.go")
	})
	reviewScreen.SelectedFile.Set("internal/tiles/cache.go")
	stageWaitUntil(t, tt, 4*time.Second, "Review cache.go diff shown", func() bool {
		return tt.HasText("expired(now time.Time)")
	})
	reviewScreen.AddNote("internal/tiles/cache.go", review.SideNew, 31, "return now.Sub(item.savedAt) > item.ttl", "Use >= here. A tile should expire at the exact limit.")
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "review-dark.png", tt)

	tt.SetDark(false)
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "review-light.png", tt)
	tt.SetDark(true)
	tt.Advance(250 * time.Millisecond)

	reviewScreen.AddNote("cmd/rill/serve.go", review.SideNew, 11, "w.WriteHeader(http.StatusNotFound)", "Log the missing key path.")
	tt.Frame()
	if err := tt.Click("Send note"); err != nil {
		t.Fatalf("click Send note: %v", err)
	}
	stageWaitUntil(t, tt, 4*time.Second, "Review notes sent as one message", func() bool {
		return len(sentReviewMsgs) == 1
	})
	if !strings.Contains(sentReviewMsgs[0], "internal/tiles/cache.go") || !strings.Contains(sentReviewMsgs[0], "cmd/rill/serve.go") {
		t.Fatalf("notes did not go as one combined message: %v", sentReviewMsgs)
	}

	sw := setwin.New(setwin.Deps{
		Settings:          setSig,
		Save:              func(settings.Settings) error { return nil },
		Service:           func() string { return "Running" },
		AtLogin:           func() bool { return false },
		SetAtLogin:        func(bool) error { return nil },
		Skills:            func() []setwin.Skill { return []setwin.Skill{{Agent: "claude-code", Name: "Claude Code", Dir: "~/.claude", State: "current"}} },
		Machines:          func() []setwin.Machine { return []setwin.Machine{{Name: "juniper-lab", Addr: "juniper-lab", Status: "Connected"}} },
		LoadConfig:        func() (*config.UserConfig, error) { return cfg, nil },
		SaveConfig:        func(*config.UserConfig) error { return nil },
		OS:                "darwin",
		ShowTrafficLights: true,
	})
	sw.SaveDelay = 0
	sw.Page.Set("terminal")
	ttSet := ui.NewTesterWith(func() {
		ui.Current().Root().Style(s.Font(uiFamily))
		theme.Apply()
		sw.View()
	}, 1040, 720, ui.TesterOptions{Dark: true})
	t.Cleanup(ttSet.Close)
	ttSet.SetScale(2)
	ttSet.Frame()
	saveStagePNG(t, outDir, "settings-dark.png", ttSet)

	ttSet.SetDark(false)
	ttSet.Frame()
	saveStagePNG(t, outDir, "settings-light.png", ttSet)

	ttSet.SetDark(true)
	sw.Query.Set("ligatures")
	ttSet.Frame()
	if !ttSet.HasText("Ligatures") {
		t.Fatalf("settings search missed Ligatures: %q", ttSet.Texts())
	}
	saveStagePNG(t, outDir, "settings-search.png", ttSet)

	var notifications []mygo.NotificationOptions
	trayCtrl := tray.New(tray.Options{
		Settings: setSig.Peek,
		Send:     func(o mygo.NotificationOptions) error { notifications = append(notifications, o); return nil },
		OnShow:   func() {},
		OnQuit:   func() {},
	})
	if trayCtrl.Ingest(tray.Event{ID: "peer-1", Kind: tray.EventAgentMail, Agent: "Worker A", Body: "internal handoff"}) {
		t.Fatal("inter-agent mail must never notify")
	}
	if !trayCtrl.Ingest(tray.Event{
		ID: "need-local", Kind: tray.EventNeedsYou, Session: "Rillmap", Window: wTests, Agent: "Tile cache",
		Body:    "When should a tile expire?",
		Options: tray.OptionsFromAgent([]string{"15 minutes", "1 hour", "1 day"}, false),
	}) {
		t.Fatal("needs-you event did not notify")
	}
	if !trayCtrl.Ingest(tray.Event{
		ID: "approve-remote", Kind: tray.EventNeedsYou, Host: "juniper-lab", Session: "Juniper", Window: farWin, Agent: "Index builder",
		Body:       "Run rebuild-index.sh on juniper-lab?",
		IsApproval: true,
		Options:    tray.OptionsFromAgent([]string{"once", "deny"}, true),
	}) {
		t.Fatal("approval event did not notify")
	}
	if !trayCtrl.Ingest(tray.Event{ID: "done-remote", Kind: tray.EventTaskEnded, Host: "juniper-lab", Session: "Juniper", Window: farWin, Agent: "Index builder", Body: "Built 42,000 vectors.", Duration: 2*time.Minute + 14*time.Second}) {
		t.Fatal("long finished task did not notify")
	}
	if len(notifications) != 3 {
		t.Fatalf("expected 3 notifications (question + approval + long task), got %d", len(notifications))
	}
	ttTray := ui.NewTesterWith(func() {
		ui.Current().Root().Style(s.Font(uiFamily))
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.Align(s.Center), s.Justify(s.Center), s.Padding(20))
		trayCtrl.View()
	}, 420, 640, ui.TesterOptions{Dark: true})
	t.Cleanup(ttTray.Close)
	ttTray.SetScale(2)
	ttTray.Frame()
	saveStagePNG(t, outDir, "tray-dark.png", ttTray)

	ttTray.SetDark(false)
	ttTray.Frame()
	saveStagePNG(t, outDir, "tray-light.png", ttTray)

	_, _ = hubVC.Call("answer-attention", map[string]any{"id": "", "answer": "1 hour"})
	select {
	case <-localAsk:
	default:
	}
	select {
	case <-remoteAsk:
	default:
	}

	copyStage2RefDrawings(t, outDir)
}

func TestStage2FirstFrameMetrics(t *testing.T) {
	measure := func(name string, w, h float32, build func() func()) {
		const runs = 5
		var total time.Duration
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range runs {
			t0 := time.Now()
			view := build()
			tt := ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: true})
			tt.Frame()
			total += time.Since(t0)
			tt.Close()
		}
		runtime.ReadMemStats(&after)
		ms := float64(total.Microseconds()) / 1000.0 / runs
		kb := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / runs
		t.Logf("stage2_first_frame_%s: %.2f ms, %.1f KB alloc (heap=%.1f KB)", name, ms, kb, float64(after.Alloc)/1024.0)
	}

	measure("files", 1440, 900, func() func() {
		sc := files.NewScreen(files.ScreenOptions{LocalName: "This Mac"})
		return func() { theme.Apply(); sc.View() }
	})
	measure("review", 1440, 900, func() func() {
		rs := changes.NewReviewScreen(changes.ReviewOptions{})
		return func() { theme.Apply(); rs.View() }
	})
	measure("settings", 1040, 720, func() func() {
		sig := ui.NewSignalFunc(settings.Default(), func(a, b settings.Settings) bool { return false })
		sw := setwin.New(setwin.Deps{
			Settings: sig, Save: func(settings.Settings) error { return nil },
			Service: func() string { return "Running" }, AtLogin: func() bool { return false },
			SetAtLogin: func(bool) error { return nil }, Skills: func() []setwin.Skill { return nil },
			Machines: func() []setwin.Machine { return nil },
			LoadConfig: func() (*config.UserConfig, error) { return config.DefaultConfig(), nil },
		})
		return func() { theme.Apply(); sw.View() }
	})
	measure("tray", 420, 560, func() func() {
		tr := tray.New(tray.Options{})
		return func() { theme.Apply(); tr.View() }
	})
}
