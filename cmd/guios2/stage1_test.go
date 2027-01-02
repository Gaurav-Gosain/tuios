//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/start"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type stagePipe struct {
	r *os.File
	w *os.File
}

func (p *stagePipe) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *stagePipe) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *stagePipe) Diagnostic() string          { return "" }
func (p *stagePipe) Close() error {
	e1 := p.r.Close()
	e2 := p.w.Close()
	if e1 != nil {
		return e1
	}
	return e2
}

var stageFontsOnce sync.Once

func registerStageFonts(t *testing.T) string {
	t.Helper()
	stageFontsOnce.Do(func() {
		repoRoot, err := filepath.Abs("../..")
		if err != nil {
			return
		}
		prevCache, hadCache := os.LookupEnv("XDG_CACHE_HOME")
		if fontDir, err := os.MkdirTemp("", "guios2-stage-fonts-*"); err == nil {
			_ = os.Setenv("XDG_CACHE_HOME", fontDir)
			defer func() {
				if hadCache {
					_ = os.Setenv("XDG_CACHE_HOME", prevCache)
				} else {
					_ = os.Unsetenv("XDG_CACHE_HOME")
				}
			}()
		}
		for _, f := range []string{"Inter-400.ttf", "Inter-500.ttf", "Inter-600.ttf"} {
			b, err := os.ReadFile(filepath.Join(repoRoot, "cmd/tuios-mobile/phone/assets/fonts", f))
			if err == nil {
				_ = ui.RegisterFont(b, "Inter")
			}
		}
		monoRegistered := false
		for _, w := range []string{"Regular", "Medium", "SemiBold", "Bold"} {
			b, err := os.ReadFile("/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-" + w + ".ttf")
			if err == nil {
				_ = ui.RegisterFont(b, "JetBrainsMono Nerd Font Mono")
				monoRegistered = true
			}
		}
		if !monoRegistered {
			for _, f := range []string{"JetBrainsMono-400.ttf", "JetBrainsMono-700.ttf"} {
				b, err := os.ReadFile(filepath.Join(repoRoot, "cmd/tuios-mobile/phone/assets/fonts", f))
				if err == nil {
					_ = ui.RegisterFont(b, "JetBrainsMono Nerd Font Mono")
				}
			}
		}
	})
	return "Inter"
}

func stageWaitUntil(t *testing.T, tt *ui.Tester, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	if tt != nil {
		tt.Frame()
	}
	if cond() {
		return
	}
	tk := time.NewTicker(30 * time.Millisecond)
	defer tk.Stop()
	dl := time.NewTimer(timeout)
	defer dl.Stop()
	for {
		select {
		case <-dl.C:
			t.Fatalf("timed out waiting for %s", desc)
		case <-tk.C:
			if tt != nil {
				tt.Frame()
			}
			if cond() {
				return
			}
		}
	}
}

func saveStagePNG(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	if dir == "" {
		return
	}
	tt.Frame()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tt.Image()); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func copyRefDrawings(t *testing.T, outDir string) {
	t.Helper()
	if outDir == "" {
		return
	}
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{
		"ref-iris-main.png":     "out/brief/iris/main.png",
		"ref-iris-light.png":    "out/brief/iris/light.png",
		"ref-iris-solo.png":     "out/brief/iris/solo.png",
		"ref-iris-start.png":    "out/brief/iris/start.png",
		"ref-iris-palette.png":  "out/brief/iris/palette.png",
		"ref-relay-palette.png": "out/brief/relay/palette.png",
		"ref-iris-agents.png":   "out/brief/iris/agents.png",
		"ref-folio-main.png":    "out/brief/folio/main.png",
	}
	for dst, srcRel := range refs {
		src, err := os.Open(filepath.Join(repoRoot, srcRel))
		if err != nil {
			continue
		}
		out, err := os.Create(filepath.Join(outDir, dst))
		if err == nil {
			_, _ = io.Copy(out, src)
			_ = out.Close()
		}
		_ = src.Close()
	}
}

func makeFakeRepo(t *testing.T, dir, branch string) {
	t.Helper()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", gitDir, err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/"+branch+"\n"), 0o644); err != nil {
		t.Fatalf("write HEAD: %v", err)
	}
}

func startStageDaemons(t *testing.T) (hubSock, farSock, fakeHome string) {
	if os.Getenv("GUIOS_CHECK_DIR") != "" && os.TempDir() == "/var/tmp/g2" {
		parityPowerStub(t)
		dir, err := os.MkdirTemp("", "g2.")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		return startStageWithLink(t, dir, nil)
	}
	return startStageWithLink(t, testutil.RuntimeDir(t), nil)
}

func startStageWithLink(t *testing.T, rtDir string, connect func(*stagePipe) bool) (hubSock, farSock, fakeHome string) {
	t.Helper()
	t.Cleanup(xdg.Reload)
	realHome, _ := os.UserHomeDir()
	base := t.TempDir()
	fakeHome = filepath.Join(base, "home")
	if err := os.MkdirAll(filepath.Join(fakeHome, ".cache"), 0o755); err != nil {
		t.Fatalf("mkdir fake cache: %v", err)
	}
	if realHome != "" {
		realMygo := filepath.Join(realHome, ".cache", "mygo")
		if _, err := os.Stat(realMygo); err == nil {
			_ = os.Symlink(realMygo, filepath.Join(fakeHome, ".cache", "mygo"))
		}
		t.Setenv("XDG_CACHE_HOME", filepath.Join(fakeHome, ".cache"))
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("SHELL", "/bin/sh")
	farSock = filepath.Join(rtDir, "far.sock")
	t.Setenv("XDG_RUNTIME_DIR", rtDir)
	t.Setenv("TUIOS_SOCKET", "")
	t.Setenv("TUIOS_SERVER", "")
	t.Setenv("TUIOS_PANE_ID", "")
	t.Setenv("TUIOS_SESSION_ID", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	xdg.Reload()
	hubSock, err := session.GetSocketPath()
	if err != nil {
		t.Fatalf("get socket path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(hubSock), 0o700); err != nil {
		t.Fatalf("mkdir socket dir: %v", err)
	}

	far := session.NewDaemon(&session.DaemonConfig{
		Version:            "v0.14.0",
		SocketPath:         farSock,
		DisableAutoRestore: true,
	})
	far.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: config.LinkCapabilities}})
	far.SetApprovalPolicy(session.ApprovalPolicy{Enabled: map[string]bool{"claude-code": true}, Hold: 30 * time.Second})
	if err := far.Start(); err != nil {
		t.Fatalf("start far daemon: %v", err)
	}
	t.Cleanup(far.Stop)

	dial := func(_ context.Context, _ federation.Host) (federation.Transport, error) {
		hubR, remoteW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		remoteR, hubW, err := os.Pipe()
		if err != nil {
			_ = hubR.Close()
			_ = remoteW.Close()
			return nil, err
		}
		hubSide := &stagePipe{r: hubR, w: hubW}
		farSide := &stagePipe{r: remoteR, w: remoteW}
		if connect != nil && !connect(hubSide) {
			_ = hubSide.Close()
			_ = farSide.Close()
			return nil, net.ErrClosed
		}
		go func() {
			_ = federation.ServeProxyFor(farSide, farSide, func(open federation.StreamOpen) (net.Conn, error) {
				path := session.LinkSocketPath(farSock)
				if open.Human {
					path = session.LinkHumanSocketPath(farSock)
				}
				return net.DialTimeout("unix", path, 3*time.Second)
			})
			_ = farSide.Close()
		}()
		return hubSide, nil
	}

	hub := session.NewDaemon(&session.DaemonConfig{
		Version:            "v0.14.0",
		SocketPath:         hubSock,
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "juniper-lab", Addr: "unused"}},
		HostDial:           dial,
	})
	hub.SetApprovalPolicy(session.ApprovalPolicy{Enabled: map[string]bool{"claude-code": true}, Hold: 30 * time.Second})
	if err := hub.Start(); err != nil {
		t.Fatalf("start hub daemon: %v", err)
	}
	t.Cleanup(hub.Stop)
	return hubSock, farSock, fakeHome
}

func dialVC(t *testing.T, sock string) *session.VerbClient {
	t.Helper()
	vc, err := session.DialVerbClientAt(sock, "v0.14.0")
	if err != nil {
		t.Fatalf("dial %s: %v", sock, err)
	}
	t.Cleanup(func() { _ = vc.Close() })
	return vc
}

func newDaemonWindow(t *testing.T, vc *session.VerbClient, sessName, title, cwd, script string, ws int) string {
	t.Helper()
	if ws > 0 {
		if _, err := vc.Call("select-workspace", map[string]any{"session": sessName, "workspace": ws}); err != nil {
			t.Fatalf("select-workspace %s/%d: %v", sessName, ws, err)
		}
	}
	params := map[string]any{
		"session": sessName,
		"name":    title,
		"cwd":     cwd,
		"command": []string{"/bin/sh", "-c", script},
	}
	raw, err := vc.Call("new-window", params)
	if err != nil {
		t.Fatalf("new-window %s/%s: %v", sessName, title, err)
	}
	var out struct {
		WindowID string `json:"window_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.WindowID == "" {
		t.Fatalf("new-window decode: %s", string(raw))
	}
	return out.WindowID
}

func askRemoteOrLocal(t *testing.T, sock, sessName, winID, question string, opts []string) <-chan string {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		vc, err := session.DialVerbClientAt(sock, "v0.14.0")
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		defer vc.Close()
		raw, err := vc.Call("ask-human", map[string]any{
			"session":  sessName,
			"window":   winID,
			"question": question,
			"options":  opts,
			"timeout":  25000,
		})
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		var out struct {
			Answer string `json:"answer"`
		}
		_ = json.Unmarshal(raw, &out)
		ch <- out.Answer
	}()
	return ch
}

func TestStage1RealDaemonEndToEndAndRenders(t *testing.T) {
	outDir := os.Getenv("GUIOS2_STAGE1_OUT")
	uiFamily := registerStageFonts(t)
	hubSock, farSock, fakeHome := startStageDaemons(t)

	rillDir := filepath.Join(fakeHome, "rillmap")
	inkbayDir := filepath.Join(fakeHome, "inkbay")
	veloraDir := filepath.Join(fakeHome, "velora")
	dotloomDir := filepath.Join(fakeHome, "dotloom")
	juniperDir := filepath.Join(fakeHome, "juniper")
	makeFakeRepo(t, rillDir, "tile-cache")
	makeFakeRepo(t, inkbayDir, "main")
	makeFakeRepo(t, veloraDir, "render-pass")
	makeFakeRepo(t, dotloomDir, "main")
	makeFakeRepo(t, juniperDir, "vector-idx")

	hubVC := dialVC(t, hubSock)
	farVC := dialVC(t, farSock)

	stageWaitUntil(t, nil, 8*time.Second, "federation link juniper-lab up", func() bool {
		raw, err := hubVC.Call("list-hosts", nil)
		if err != nil {
			return false
		}
		var out struct {
			Hosts []struct {
				Host   string `json:"host"`
				Status string `json:"status"`
			} `json:"hosts"`
		}
		if json.Unmarshal(raw, &out) != nil {
			return false
		}
		for _, h := range out.Hosts {
			if h.Host == "juniper-lab" && h.Status == "up" {
				return true
			}
		}
		return false
	})

	cfg := config.DefaultConfig()
	set := settings.Default()
	set.FontFamily = "JetBrainsMono Nerd Font Mono"
	if set.Ligatures {
		t.Fatal("default terminal settings must disable ligatures")
	}

	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	st := store.New(cl)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	hm := hosts.NewModel()

	var uiCtx *ui.Context
	post := func(fn func()) {
		if uiCtx != nil {
			uiCtx.Post(fn)
		} else {
			fn()
		}
	}

	cl.OnEvent(func(m proto.Message) { post(func() { st.Event(m) }) })

	ag := agents.New("This Mac", post)
	ag.MonoFont = "JetBrainsMono Nerd Font Mono"
	ag.ChangesCount.Set(3)
	t.Cleanup(ag.Close)

	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	pal.OS = "darwin"
	stScreen := start.New(start.Deps{Reg: reg, Config: func() *config.UserConfig { return cfg }, OS: "darwin"})
	router := keys.New(cfg, keys.Options{})
	keys.StoreActions(router, st)
	panes := term.NewPanes(client.Local{NoStart: true}, set, router)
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
	reviewCount := ui.NewSignal(3)

	sb := sidebar.New(st, sidebar.Options{
		Machine:           "This Mac",
		Search:            pal.Show,
		Inbox:             func() { ag.Open.Set(true) },
		InboxCount:        ag.NeedsCount,
		Agents:            func() { ag.Open.Set(!ag.Open.Peek()) },
		AgentsOpen:        ag.Open,
		ReviewCount:       reviewCount,
		ShowWorkspaceMaps: true,
		Metrics:           metrics,
		Hosts:             hm,
		Key: func(a string) string {
			if a == "palette.open" {
				return actions.ChordFor("mod+shift+p", "darwin")
			}
			return ""
		},
	})
	sh := shell.New(st, shell.Options{
		Sidebar:           sb.View,
		Empty:             stScreen.Screen,
		Workspaces:        func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
		ModeActive:        ag.Open.Get,
		ModeTopBar:        func() { ag.TopBar(st) },
		ModeView:          ag.View,
		StageActions:      true,
		ShowTrafficLights: true,
	})
	h := actions.NewHandlers(reg, actions.Deps{
		Store: st, Sidebar: sh.SidebarShown, Settings: ui.NewSignalFunc(set, func(a, b settings.Settings) bool { return false }),
		Config: func() *config.UserConfig { return cfg }, Palette: pal.Show, Post: post,
	})
	reg.Handle(func() { ag.Open.Set(!ag.Open.Peek()) }, "agents.toggle")

	tt := ui.NewTesterWith(func() {
		uiCtx = ui.Current()
		uiCtx.Root().Style(s.Font(uiFamily))
		sh.View()
		h.View()
		pal.View()
		hm.Attach(uiCtx, cl)
	}, 1440, 900, ui.TesterOptions{Dark: true, Now: time.Now()})
	t.Cleanup(tt.Close)
	tt.SetTitleBar(ui.TitleBar{Left: 76, Height: 48})
	tt.SetScale(2)

	cl.Go("subscribe", nil, nil)
	ag.AttachLocal(hubSock)

	stageWaitUntil(t, tt, 6*time.Second, "first start screen on empty daemon", func() bool {
		return tt.HasText("Start a session") && tt.HasText("Connect to a machine")
	})
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "start.png", tt)

	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session Rillmap: %v", err)
	}
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Inkbay", "cwd": inkbayDir}); err != nil {
		t.Fatalf("new-session Inkbay: %v", err)
	}
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Velora", "cwd": veloraDir}); err != nil {
		t.Fatalf("new-session Velora: %v", err)
	}
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Dotloom", "cwd": dotloomDir}); err != nil {
		t.Fatalf("new-session Dotloom: %v", err)
	}
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Rillmap", "accent": "#b8a1f5"})
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Inkbay", "accent": "#4cc9b0"})
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Velora", "accent": "#f472b6"})
	_, _ = hubVC.Call("set-session-accent", map[string]any{"session": "Dotloom", "accent": "#94a3b8"})

	_ = newDaemonWindow(t, hubVC, "Inkbay", "Tests", inkbayDir, `printf 'inkbay ready\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Velora", "Renderer", veloraDir, `printf 'velora renderer\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Velora", "Shaders", veloraDir, `printf 'velora shaders\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Velora", "Logs", veloraDir, `printf 'velora logs\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "Dotloom", "Worker", dotloomDir, `printf 'dotloom worker\n'; sleep 60`, 1)

	rawWins, _ := hubVC.Call("list-windows", map[string]any{"session": "Rillmap"})
	var initWins struct {
		Windows []struct {
			ID string `json:"window_id"`
		} `json:"windows"`
	}
	_ = json.Unmarshal(rawWins, &initWins)

	shellScript := `printf '\033[38;5;141m~/rillmap\033[0m \033[38;5;244mtile-cache\033[0m\n'
printf '\033[38;5;114m❯\033[0m git status --short --branch\n'
printf '## \033[38;5;114mtile-cache\033[0m...origin/tile-cache\n'
printf ' \033[38;5;176mM\033[0m cmd/rill/serve.go\n'
printf ' \033[38;5;176mM\033[0m internal/tiles/cache.go\n'
printf ' \033[38;5;176mM\033[0m internal/tiles/cache_test.go\n\n'
printf '\033[38;5;114m❯\033[0m go test ./internal/tiles -run Cache -v\n'
printf '=== RUN   TestCacheHit\n'
printf '\033[38;5;114m--- PASS:\033[0m TestCacheHit (0.00s)\n'
printf '=== RUN   TestCacheMiss\n'
printf '\033[38;5;114m--- PASS:\033[0m TestCacheMiss (0.01s)\n'
printf '=== RUN   TestCacheEviction\n'
printf '\033[38;5;114m--- PASS:\033[0m TestCacheEviction (0.02s)\n'
printf '\033[38;5;114mPASS\033[0m\n'
printf 'ok      rillmap/internal/tiles   0.034s\n\n'
printf '\033[38;5;141m~/rillmap\033[0m \033[38;5;244mtile-cache\033[0m\n'
printf '\033[38;5;114m❯\033[0m '
sleep 60`

	testsScript := `printf '\033[38;5;141m~/rillmap\033[0m \033[38;5;244mtile-cache\033[0m\n'
printf '\033[38;5;114m❯\033[0m git diff --stat\n'
printf ' cmd/rill/serve.go            |  6 \033[38;5;114m++++\033[38;5;203m--\033[0m\n'
printf ' internal/tiles/cache.go      | 11 \033[38;5;114m+++++++++\033[38;5;203m--\033[0m\n'
printf ' internal/tiles/cache_test.go | 14 \033[38;5;114m++++++++++++++\033[0m\n'
printf ' 3 files changed, 27 insertions(+), 4 deletions(-)\n\n'
printf '\033[38;5;114m❯\033[0m rill watch ./internal/tiles\n'
printf '\033[38;5;244mWatching 12 files for changes\033[0m\n\n'
printf '14:32:07  cache.go\n'
printf '\033[38;5;114m✓ 18 tests passed in 0.034s\033[0m\n'
sleep 60`

	serverScript := `printf '\033[38;5;114m❯\033[0m rill serve --port 4040\n'
printf '\033[38;5;114mReady\033[0m  \033[38;5;117mhttp://localhost:4040\033[0m\n\n'
printf '\033[38;5;244m14:32:08\033[0m  \033[38;5;141mGET\033[0m  /tiles/12/142/12.png  \033[38;5;114m200\033[0m   10 ms\n'
printf '\033[38;5;244m14:32:09\033[0m  \033[38;5;141mGET\033[0m  /tiles/12/143/12.png  \033[38;5;114m200\033[0m    2 ms\n'
printf '\033[38;5;244m14:32:10\033[0m  \033[38;5;141mGET\033[0m  /tiles/12/145/12.png  \033[38;5;114m200\033[0m    1 ms\n'
printf '\033[38;5;244m14:32:12\033[0m  \033[38;5;141mGET\033[0m  /tiles/12/146/13.png  \033[38;5;114m200\033[0m    2 ms\n'
printf '\033[38;5;244m14:32:14\033[0m  \033[38;5;141mGET\033[0m  /tiles/12/147/14.png  \033[38;5;114m200\033[0m    1 ms\n'
sleep 60`

	wShell := newDaemonWindow(t, hubVC, "Rillmap", "Shell", rillDir, shellScript, 1)
	for _, old := range initWins.Windows {
		_, _ = hubVC.Call("close-window", map[string]any{"session": "Rillmap", "window": old.ID})
	}
	wTests := newDaemonWindow(t, hubVC, "Rillmap", "Tests", rillDir, testsScript, 1)
	wServer := newDaemonWindow(t, hubVC, "Rillmap", "Server", rillDir, serverScript, 1)

	_ = newDaemonWindow(t, hubVC, "Rillmap", "Preview", rillDir, `printf 'Preview server\n'; sleep 60`, 2)
	_ = newDaemonWindow(t, hubVC, "Rillmap", "Inspector", rillDir, `printf 'Tile inspector\n'; sleep 60`, 2)
	_ = newDaemonWindow(t, hubVC, "Rillmap", "Docs", rillDir, `printf 'Rillmap documentation\n'; sleep 60`, 3)

	_, _ = hubVC.Call("set-workspace-name", map[string]any{"session": "Rillmap", "workspace": 1, "name": "Build"})
	_, _ = hubVC.Call("set-workspace-name", map[string]any{"session": "Rillmap", "workspace": 2, "name": "Preview"})
	_, _ = hubVC.Call("set-workspace-name", map[string]any{"session": "Rillmap", "workspace": 3, "name": "Docs"})
	_, _ = hubVC.Call("select-workspace", map[string]any{"session": "Rillmap", "workspace": 1})
	_, _ = hubVC.Call("focus-window", map[string]any{"session": "Rillmap", "window": wShell})

	stageWaitUntil(t, tt, 10*time.Second, "Rillmap 3 panes and Folio workspaces live", func() bool {
		if !tt.HasText("Rillmap") || !tt.HasText("Build") || !tt.HasText("Preview") || !tt.HasText("Docs") || !tt.HasText("Workspaces") || !tt.HasText("juniper-lab") || !tt.HasText("Connected") {
			return false
		}
		p1 := panes.Pane(wShell)
		p2 := panes.Pane(wTests)
		p3 := panes.Pane(wServer)
		return p1.State.Peek() == term.Live && p2.State.Peek() == term.Live && p3.State.Peek() == term.Live
	})

	stageWaitUntil(t, tt, 6*time.Second, "real terminal output rendered in all 3 panes", func() bool {
		return panes.Pane(wShell).Terminal() != nil &&
			panes.Pane(wTests).Terminal() != nil &&
			panes.Pane(wServer).Terminal() != nil
	})
	tk := time.NewTicker(250 * time.Millisecond)
	<-tk.C
	tk.Stop()
	tt.Advance(250 * time.Millisecond)

	for _, forbidden := range []string{"guios-build", "gaurav", "tuios-co", "/home/"} {
		if tt.HasText(forbidden) {
			t.Fatalf("render leaked real host path %q: %q", forbidden, tt.Texts())
		}
	}
	if ag.NeedsCount.Peek() != 0 {
		t.Fatalf("solo mode should have 0 needs, got %d", ag.NeedsCount.Peek())
	}
	saveStagePNG(t, outDir, "solo.png", tt)

	pal.ShowWith("split right")
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("Split right") || !tt.HasText("Open a shell beside this one.") {
		t.Fatalf("palette split preview missing: %q", tt.Texts())
	}
	saveStagePNG(t, outDir, "palette.png", tt)
	pal.Open.Set(false)
	tt.Advance(250 * time.Millisecond)

	localAsk := askRemoteOrLocal(t, hubSock, "Rillmap", wTests, "When should a tile expire?", []string{"15 minutes", "1 hour", "1 day"})
	stageWaitUntil(t, tt, 8*time.Second, "local agent badge live", func() bool {
		ag.RefreshNow()
		tt.Frame()
		return ag.NeedsCount.Peek() >= 1
	})
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "main-dark.png", tt)

	tt.SetDark(false)
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "main-light.png", tt)

	tt.SetDark(true)
	tt.Advance(250 * time.Millisecond)

	if _, err := farVC.Call("new-session", map[string]any{"name": "Juniper", "cwd": juniperDir}); err != nil {
		t.Fatalf("far new-session: %v", err)
	}
	farWin := newDaemonWindow(t, farVC, "Juniper", "Index builder", juniperDir, `printf 'Building tile index...\n'; sleep 60`, 1)

	remoteAsk := askRemoteOrLocal(t, farSock, "Juniper", farWin, "Rebuild the vector index?", []string{"Keep current", "Rebuild now"})

	stageWaitUntil(t, tt, 10*time.Second, "local and remote federation agents listed", func() bool {
		ag.RefreshNow()
		tt.Frame()
		return ag.NeedsCount.Peek() >= 2
	})

	localKey := "\x00Rillmap\x00" + wTests
	remoteKey := "juniper-lab\x00Juniper\x00" + farWin
	baseClock := time.Date(2026, 6, 15, 14, 32, 0, 0, time.Local).UnixNano()
	ag.SetSeedConversation(localKey, []appui.Entry{
		{ID: "u1", At: baseClock - int64(2*time.Minute), Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Expire stale tiles on read. Add a test."},
		{ID: "a1", At: baseClock - int64(90*time.Second), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "I found the lookup in `cache.go`. I will test both sides of the time limit."},
		{ID: "t1", At: baseClock - int64(75*time.Second), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindToolCall, Tool: "Read", Target: "internal/tiles/cache.go", ToolID: "c1", Status: transcriptview.StatusOK},
		{ID: "t2", At: baseClock - int64(60*time.Second), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindToolCall, Tool: "Edit", Target: "internal/tiles/cache.go", ToolID: "c2", Status: transcriptview.StatusOK, Diff: &transcriptview.Diff{Added: 27, Removed: 4}},
		{ID: "t3", At: baseClock - int64(45*time.Second), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindToolCall, Tool: "Bash", Command: "go test ./internal/tiles", ToolID: "c3", Status: transcriptview.StatusOK},
		{ID: "a2", At: baseClock - int64(15*time.Second), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "The tests pass with a one-hour limit. I need a default for the server."},
	})
	ag.SetSeedConversation(remoteKey, []appui.Entry{
		{ID: "ru1", At: baseClock - int64(3*time.Minute), Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Check the tile vector index on `juniper-lab`."},
		{ID: "ra1", At: baseClock - int64(30*time.Second), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "The schema version in `index.meta` is one revision behind. Rebuild takes 40 seconds."},
	})

	ag.Open.Set(true)
	ag.Select(localKey)
	ag.SelectedOption.Set(1)
	tt.Advance(agents.AskSettle)
	if !tt.HasText("When should a tile expire?") || !tt.HasText("1 hour") {
		t.Fatalf("agents view missing question card: %q", tt.Texts())
	}
	saveStagePNG(t, outDir, "agents.png", tt)

	ag.Select(remoteKey)
	ag.SelectedOption.Set(1)
	tt.Advance(agents.AskSettle)
	if !tt.HasText("juniper-lab") || !tt.HasText("Rebuild the vector index?") {
		t.Fatalf("remote federation agent missing: %q", tt.Texts())
	}
	saveStagePNG(t, outDir, "agents-remote.png", tt)

	var notices []string
	ag.Notify = func(msg string) { notices = append(notices, msg) }
	if err := tt.Click("Rebuild now"); err != nil {
		t.Fatalf("answer remote question: %v", err)
	}
	select {
	case got := <-remoteAsk:
		if got != "Rebuild now" {
			t.Fatalf("remote federation answer = %q, want Rebuild now", got)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for remote federation answer")
	}

	stageWaitUntil(t, tt, 8*time.Second, "answered remote question reflected", func() bool {
		return slices.ContainsFunc(notices, func(n string) bool { return strings.HasPrefix(n, "Sent “Rebuild now” to ") })
	})
	ag.Select(localKey)
	ag.SelectedOption.Set(1)
	tt.Advance(agents.AskSettle)
	if err := tt.Click("1 hour"); err != nil {
		t.Fatalf("answer local question: %v", err)
	}
	select {
	case got := <-localAsk:
		if got != "1 hour" {
			t.Fatalf("local answer = %q, want 1 hour", got)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for local answer")
	}
	stageWaitUntil(t, tt, 5*time.Second, "answered local question reflected", func() bool {
		return slices.Contains(notices, "Sent “1 hour” to Tests.") || tt.HasText("Sent “1 hour” to Tests.")
	})
	tt.Advance(250 * time.Millisecond)
	saveStagePNG(t, outDir, "agents-answered.png", tt)

	copyRefDrawings(t, outDir)
}
