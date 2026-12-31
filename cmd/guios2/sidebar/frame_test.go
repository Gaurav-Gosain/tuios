package sidebar

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/transfers"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func mockState() *proto.State {
	p := func(id, title, dir string) proto.Pane {
		return proto.Pane{ID: id, Title: title, Process: title, Shell: "zsh", Dir: dir, Status: proto.Idle}
	}
	web := proto.Session{ID: "web", Name: "web", Project: "devbox", Workspace: 1, Focus: "w1",
		Workspaces: []proto.Workspace{{N: 1, Panes: 3}, {N: 2, Panes: 1, Name: "logs", Status: proto.Working}},
		Panes:      []proto.Pane{p("w1", "auth-refresh", "/src/web"), p("w2", "go test", "/src/web"), p("w3", "tail -f api.log", "/src/web/logs")},
		Layout: &proto.Layout{Row: true, Ratio: 0.6, A: &proto.Layout{Pane: "w1"},
			B: &proto.Layout{Ratio: 0.5, A: &proto.Layout{Pane: "w2"}, B: &proto.Layout{Pane: "w3"}}}}
	web.Panes[0].Agent, web.Panes[0].Status = "claude", proto.Waiting
	api := proto.Session{ID: "api", Name: "api", Project: "devbox", Workspace: 1,
		Panes:  []proto.Pane{p("a1", "claude", "/src/api"), p("a2", "zsh", "/src/api")},
		Layout: &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "a1"}, B: &proto.Layout{Pane: "a2"}}}
	api.Panes[0].Agent, api.Panes[0].Status = "claude", proto.Working
	tuios := proto.Session{ID: "tuios", Name: "tuios", Project: "laptop", Workspace: 1,
		Panes:  []proto.Pane{p("t1", "nvim", "/dev/tuios"), p("t2", "zsh", "/dev/tuios")},
		Layout: &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "t1"}, B: &proto.Layout{Pane: "t2"}}}
	infra := proto.Session{ID: "infra", Name: "infra", Project: "build-01", Workspace: 1, Panes: []proto.Pane{p("i1", "terraform", "/infra")}}
	infra.Panes[0].Status = proto.Failed
	dot := proto.Session{ID: "dotfiles", Name: "dotfiles", Project: "laptop", Workspace: 1, Panes: []proto.Pane{p("d1", "zsh", "/dotfiles")}}
	st := &proto.State{Viewed: "web"}
	for _, ss := range []proto.Session{web, api, tuios, infra, dot} {
		ss.Pane = ss.Panes[0]
		st.Sessions = append(st.Sessions, ss)
	}
	return st
}

const frameFont = "JetBrainsMono NFM"

func registerFrameFont(t *testing.T) {
	for _, w := range []string{"Regular", "Medium", "SemiBold", "Bold"} {
		b, err := os.ReadFile("/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-" + w + ".ttf")
		if err != nil {
			t.Skipf("no frame font: %v", err)
		}
		if err := ui.RegisterFont(b, frameFont); err != nil {
			t.Fatal(err)
		}
	}
}

// TestFrames writes the window at 2x, dark and light, to the folder
// GUIOS2_FRAMES names, for a side by side look with the mocks.
func TestFrames(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	if runtime.GOOS != "darwin" {
		registerFrameFont(t)
	}
	for _, dark := range []bool{true, false} {
		st := store.New(&fakeDaemon{})
		st.Conn.Set(store.Conn{Phase: store.Connected})
		st.Apply(mockState())
		start := time.Now().Add(-42 * time.Second).UnixNano()
		agents := ui.NewSignalFunc([]client.Agent{{Window: "w1", Session: "web", Name: "auth-refresh", Harness: "claude", SubagentList: []daemonclient.SubagentInfo{
			{ID: "x", Type: "Explore", Description: "find the token check", State: "running", StartedAt: start},
			{ID: "y", Type: "Explore", Description: "read the refresh tests", State: "done", StartedAt: start, EndedAt: start + int64(18*time.Second)},
		}}}, nil)
		dock := func() config.DockConfig {
			return dockWith(map[string]config.DockCustomConfig{
				"cpu":  {Command: "printf 'cpu 12%%'"},
				"git":  {Command: "printf 'main +2'", OnClick: "true"},
				"pods": {Command: "printf '3 pods'"},
			}, "custom/cpu", "custom/git", "custom/pods")
		}
		hm := hosts.NewModel()
		tm := transfers.NewModel()
		sb := New(st, Options{Machine: "devbox", AgentList: agents, Dock: dock, Hosts: hm, Transfers: tm, Key: func(a string) string {
			if a == "palette.open" {
				return "⌘K"
			}
			return ""
		}})
		sh := shell.New(st, shell.Options{Sidebar: sb.View, Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{}) }})
		tt := ui.NewTesterWith(func() {
			if runtime.GOOS != "darwin" {
				ui.Current().Root().Style(s.Font(frameFont))
			}
			sh.View()
			hm.Attach(ui.Current(), frameHosts{})
			tm.Attach(ui.Current(), frameTransfers{})
		}, 1440, 900, ui.TesterOptions{Dark: dark, Now: time.Now()})
		tt.SetTitleBar(ui.TitleBar{Left: 78, Height: 52})
		tt.SetScale(2)
		waitFor(tt, func() bool {
			return tt.HasText("3 pods") && tt.HasText("cpu 12%") && tt.HasText("build-01") && tt.HasText("results.parquet")
		})
		name := "sidebar-light.png"
		if dark {
			name = "sidebar-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
		tt.Close()
	}
}

type frameHosts struct{}

func (frameHosts) Hosts() ([]client.HostReport, client.HostReport, error) {
	return []client.HostReport{{Host: "build-01", Addr: "ci@build-01", Status: client.HostUp, DaemonVersion: "0.12.0", Cores: 16, Load1: 3.2, RTTMillis: 12, Sessions: 1}}, client.HostReport{}, nil
}

func (frameHosts) RetryHost(string) error { return nil }

type frameTransfers struct{}

func (frameTransfers) Transfers() ([]client.Transfer, error) {
	return []client.Transfer{
		{ID: "t1", Name: "results.parquet", Dst: client.Endpoint{Host: "build-01"}, State: "running", Created: 2, Done: 62, Size: 100},
		{ID: "t2", Name: "notes.md", State: "done", Created: 1, Done: 4, Size: 4},
	}, nil
}

func (frameTransfers) StartTransfer(client.Endpoint, client.Endpoint) (client.Transfer, error) {
	return client.Transfer{}, nil
}

func (frameTransfers) CancelTransfer(string) error { return nil }

func (frameTransfers) ClearTransfers() error { return nil }
