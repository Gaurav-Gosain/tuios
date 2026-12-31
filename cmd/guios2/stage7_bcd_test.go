//go:build linux || darwin

package main

import (
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/scrollback"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestStage7PartBSmallMoments(t *testing.T) {
	t.Run("count-badge-animates-and-respects-reduced-motion", func(t *testing.T) {
		show := ui.NewSignal(false)
		cnt := ui.NewSignal("1")
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			ui.Column().Style(s.Padding(20), s.Background(theme.Base)).Children(func() {
				ui.Show(show.Get, func() {
					theme.CountBadge(cnt.Get, theme.NeedSoft, theme.Need)
				})
			})
		}, 200, 120, ui.TesterOptions{Dark: true, Now: time.Unix(1700000000, 0)})
		t.Cleanup(tt.Close)
		tt.Frame()
		show.Set(true)
		f0 := cloneRGBA(tt.Image())
		tt.Frame()
		if !tt.Animating() {
			t.Fatal("count badge did not animate when count appeared")
		}
		tt.Advance(140 * time.Millisecond)
		if rgbaEqual(f0, tt.Image()) {
			t.Fatal("count badge did not update visually")
		}
		cnt.Set("2")
		tt.Frame()
		if !tt.HasText("2") {
			t.Fatal("count badge does not show updated count 2")
		}

		showR := ui.NewSignal(false)
		cntR := ui.NewSignal("1")
		ttR := ui.NewTesterWith(func() {
			theme.Apply()
			ui.Column().Style(s.Padding(20), s.Background(theme.Base)).Children(func() {
				ui.Show(showR.Get, func() {
					theme.CountBadge(cntR.Get, theme.NeedSoft, theme.Need)
				})
			})
		}, 200, 120, ui.TesterOptions{Dark: true, ReduceMotion: true, Now: time.Unix(1700000000, 0)})
		t.Cleanup(ttR.Close)
		ttR.Frame()
		showR.Set(true)
		ttR.Frame()
		if ttR.Animating() {
			t.Fatal("count badge animated under ReduceMotion")
		}
	})

	t.Run("copy-says-copied-where-the-hand-is", func(t *testing.T) {
		sb := scrollback.New(scrollback.Options{})
		sb.Lines.Set([]scrollback.Line{
			{Num: 1, Text: "tile-cache ready"},
			{Num: 2, Text: "listening on :4040"},
		})
		sb.Title.Set("server")
		sb.Open.Set(true)
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			sb.View()
		}, 1100, 720, ui.TesterOptions{Dark: true})
		t.Cleanup(tt.Close)
		tt.Frame()
		if !tt.HasText("Copy") {
			t.Fatal("expected Copy button")
		}
		if err := tt.Click("Copy scrollback"); err != nil {
			t.Fatalf("click copy: %v", err)
		}
		tt.Frame()
		if !tt.HasText("Copied") {
			t.Fatal("expected Copy button to switch in place to Copied")
		}
		if got := tt.Clipboard(); !strings.Contains(got, "tile-cache ready") {
			t.Fatalf("expected clipboard to contain scrollback text, got %q", got)
		}
	})

	t.Run("empty-inbox-empty-session-and-empty-agents-have-one-line-and-one-action", func(t *testing.T) {
		openedAgents := false
		tr := tray.New(tray.Options{OnShow: func() { openedAgents = true }})
		ttTray := ui.NewTesterWith(func() {
			theme.Apply()
			tr.View()
		}, 420, 480, ui.TesterOptions{Dark: true})
		t.Cleanup(ttTray.Close)
		ttTray.Frame()
		if !ttTray.HasText("No agents need you.") {
			t.Fatal("empty Inbox missing one-line message")
		}
		if err := ttTray.Click("Open Agents"); err != nil {
			t.Fatalf("empty Inbox missing action button: %v", err)
		}
		if !openedAgents {
			t.Fatal("empty Inbox action button did not fire OnShow")
		}

		slot.Register(slot.Terminal, nil)
		st := store.New(noopCommander{})
		st.Conn.Set(store.Conn{Phase: store.Connected})
		st.Apply(&proto.State{
			Viewed:   "empty-sess",
			Sessions: []proto.Session{{ID: "empty-sess", Name: "Empty", Workspace: 1}},
		})
		sh := shell.New(st, shell.Options{})
		ttSess := ui.NewTesterWith(func() {
			theme.Apply()
			sh.View()
		}, 1100, 720, ui.TesterOptions{Dark: true})
		t.Cleanup(ttSess.Close)
		ttSess.Frame()
		if !ttSess.HasText("This session has no windows.") {
			t.Fatal("empty session missing one-line message")
		}
		if err := ttSess.Click("New window"); err != nil {
			t.Fatalf("empty session missing New pane action: %v", err)
		}

		newAgentClicked := false
		ag := agents.New("This Mac", func(fn func()) { fn() })
		t.Cleanup(ag.Close)
		ag.OnNew = func() { newAgentClicked = true }
		ttAg := ui.NewTesterWith(func() {
			theme.Apply()
			ag.View()
		}, 1100, 720, ui.TesterOptions{Dark: true})
		t.Cleanup(ttAg.Close)
		ttAg.Frame()
		if !ttAg.HasText("No agents are running.") {
			t.Fatal("empty agents list missing one-line message")
		}
		if err := ttAg.Click("New agent"); err != nil {
			t.Fatalf("empty agents list missing New agent action: %v", err)
		}
		if !newAgentClicked {
			t.Fatal("empty agents action did not invoke OnNew")
		}
	})

	t.Run("unknown-agent-time-shows-nothing-never-20818d", func(t *testing.T) {
		ag := agents.New("This Mac", func(fn func()) { fn() })
		t.Cleanup(ag.Close)
		ag.Rows.Set([]agents.Row{
			{Key: "/s/w1", Machine: "This Mac", Session: "s", Window: "w1", Name: "no-time", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: 0, Preview: "Running"},
			{Key: "/s/w2", Machine: "This Mac", Session: "s", Window: "w2", Name: "old-bogus", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: 1000, Preview: "Running"},
			{Key: "/s/w3", Machine: "This Mac", Session: "s", Window: "w3", Name: "real-secs", Harness: "claude", Group: appui.GroupWorking, State: dc.AgentWorking, StateAt: time.Now().Add(-5 * time.Minute).Unix(), Preview: "Running"},
		})
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			ag.View()
		}, 1280, 800, ui.TesterOptions{Dark: true})
		t.Cleanup(tt.Close)
		tt.Frame()
		if tt.HasText("20818d") || tt.HasText("now") {
			t.Fatalf("unknown or bogus agent timestamp rendered stale text: texts=%v", tt.Texts())
		}
		if !tt.HasText("5m") {
			t.Fatalf("expected valid unix-seconds timestamp to render 5m: texts=%v", tt.Texts())
		}
	})
}

func TestStage7PartCTextHygiene(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		lines := strings.Split(string(b), "\n")
		for i, ln := range lines {
			trim := strings.TrimSpace(ln)
			if strings.HasPrefix(trim, "//") {
				continue
			}
			if strings.Contains(ln, "—") || strings.Contains(ln, `\u2014`) {
				t.Errorf("%s:%d contains em-dash in non-comment code: %s", path, i+1, trim)
			}
			if strings.Contains(ln, `!"`) && !strings.Contains(ln, `{"1", "!"}`) && !strings.Contains(ln, `"/!"`) && !strings.Contains(ln, `return "!"`) && !strings.Contains(ln, `"@ # !"`) {
				t.Errorf("%s:%d contains exclamation mark in UI string: %s", path, i+1, trim)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk cmd/guios2: %v", err)
	}
}

func savePNG(t *testing.T, dir, name string, tt *ui.Tester) {
	t.Helper()
	if dir == "" {
		return
	}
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

func assertInsideViewport(t *testing.T, tt *ui.Tester, label string, winW, winH float32) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing %q at %.0fx%.0f", label, winW, winH)
	}
	if r.W <= 4 || r.H <= 4 {
		t.Fatalf("%q collapsed to %.1fx%.1f at %.0fx%.0f", label, r.W, r.H, winW, winH)
	}
	if r.X < -1 || r.Y < -1 || r.X+r.W > winW+2 || r.Y+r.H > winH+2 {
		t.Fatalf("%q clipped outside viewport %.0fx%.0f: rect=%+v", label, winW, winH, r)
	}
	return r
}

func TestStage7PartDFourSizesBothLooks125Percent(t *testing.T) {
	outDir := os.Getenv("GUIOS2_STAGE7_SIZES")
	uiFamily := registerStageFonts(t)
	slot.Register(slot.Terminal, nil)
	slot.Register(slot.Browser, nil)

	sizes := []struct {
		name string
		w, h float32
	}{
		{"900x600", 900, 600},
		{"1280x800", 1280, 800},
		{"1920x1200", 1920, 1200},
		{"3440x1440", 3440, 1440},
	}

	for _, sz := range sizes {
		for _, dark := range []bool{true, false} {
			look := "light"
			if dark {
				look = "dark"
			}
			t.Run(fmt.Sprintf("%s-%s", sz.name, look), func(t *testing.T) {
				cfg := config.DefaultConfig()
				st := store.New(noopCommander{})
				st.Conn.Set(store.Conn{Phase: store.Connected})
				st.Apply(motionState(1, true))

				ag := agents.New("This Mac", func(fn func()) { fn() })
				t.Cleanup(ag.Close)
				ag.MonoFont = "JetBrainsMono Nerd Font Mono"
				ag.Rows.Set([]agents.Row{
					{
						Key:     "\x00Rillmap\x00p2",
						Machine: "This Mac",
						Session: "Rillmap",
						Window:  "p2",
						Name:    "tile-cache",
						Harness: "claude",
						Group:   appui.GroupNeeds,
						State:   dc.AgentNeedsInput,
						StateAt: time.Now().Unix(),
						Preview: "Keep 1 hour TTL for preview builds?",
						Item: &dc.AttentionItem{
							ID: "ask-1", Kind: dc.AttentionAsk, Summary: "Keep 1 hour TTL for preview builds?",
							Options: []string{"15 minutes", "1 hour", "1 day"},
						},
					},
					{
						Key:     "juniper-lab\x00Rillmap\x00p3",
						Host:    "juniper-lab",
						Machine: "juniper-lab",
						Session: "Rillmap",
						Window:  "p3",
						Name:    "vector-bake",
						Harness: "codex",
						Group:   appui.GroupWorking,
						State:   dc.AgentWorking,
						StateAt: time.Now().Unix() - 20,
						Preview: "Rebuilding zoom 12 vector tiles",
					},
				})
				ag.NeedsCount.Set(1)
				ag.SetSeedConversation("\x00Rillmap\x00p2", []appui.Entry{
					{ID: "u1", Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Expire stale tiles on read."},
					{ID: "a1", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "Updated `cache.go` and verified all unit tests."},
				})
				ag.Select("\x00Rillmap\x00p2")

				hm := hosts.NewModel()
				hm.Reports.Set([]client.HostReport{
					{Host: "juniper-lab", Status: client.HostUp, DaemonVersion: "v0.14.0", RTTMillis: 2, Sessions: 2},
				})

				mode := ui.NewSignal("")
				reg := actions.NewRegistry()
				pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
				sb := sidebar.New(st, sidebar.Options{
					Machine:           "This Mac",
					Search:            pal.Show,
					InboxCount:        ag.NeedsCount,
					AgentCount:        ui.NewMemo(func() int { return len(ag.Rows.Get()) }),
					Agents:            func() { mode.Set("agents") },
					AgentsOpen:        ui.NewMemo(func() bool { return mode.Get() == "agents" }),
					Hosts:             hm,
					ShowWorkspaceMaps: true,
				})
				sh := shell.New(st, shell.Options{
					Sidebar:           sb.View,
					Workspaces:        func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
					ModeActive:        func() bool { return mode.Get() != "" },
					ModeTopBar:        func() { ag.TopBar(st) },
					ModeView:          ag.View,
					StageActions:      true,
					ShowTrafficLights: true,
				})
				_ = actions.NewHandlers(reg, actions.Deps{Store: st, Sidebar: sh.SidebarShown, Palette: pal.Show})

				tt := ui.NewTesterWith(func() {
					ui.Current().Root().Style(s.Font(uiFamily))
					sh.View()
					pal.View()
				}, sz.w, sz.h, ui.TesterOptions{Dark: dark, ReduceMotion: true})
				t.Cleanup(tt.Close)
				tt.SetZoom(1.25)
				tt.Frame()

				assertInsideViewport(t, tt, "Shell", sz.w, sz.h)
				assertInsideViewport(t, tt, "Server", sz.w, sz.h)
				assertInsideViewport(t, tt, "Agents", sz.w, sz.h)
				if sz.w == 3440 {
					rEq := assertInsideViewport(t, tt, "Equalize splits", sz.w, sz.h)
					if rEq.X+rEq.W < 3200 {
						t.Fatalf("ultrawide 3440x1440 top bar did not span window: right edge=%.1f of %.1f", rEq.X+rEq.W, sz.w)
					}
				}
				savePNG(t, outDir, fmt.Sprintf("stage-%s-%s.png", sz.name, look), tt)

				mode.Set("agents")
				tt.Frame()
				assertInsideViewport(t, tt, "tile-cache", sz.w, sz.h)
				rSend := assertInsideViewport(t, tt, "Send reply", sz.w, sz.h)
				assertInsideViewport(t, tt, "New agent", sz.w, sz.h)
				if sz.w == 3440 && rSend.X+rSend.W < 3100 {
					t.Fatalf("ultrawide 3440x1440 agents detail did not use available room: right edge=%.1f of %.1f", rSend.X+rSend.W, sz.w)
				}
				if sz.w == 900 || sz.w == 3440 {
					savePNG(t, outDir, fmt.Sprintf("agents-%s-%s.png", sz.name, look), tt)
				}
			})
		}
	}
}
