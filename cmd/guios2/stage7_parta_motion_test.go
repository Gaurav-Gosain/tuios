//go:build linux || darwin

package main

import (
	"fmt"
	"image"
	"os"
	"runtime"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type stage7Rig struct {
	tt    *ui.Tester
	st    *store.Store
	sh    *shell.Shell
	pal   *palette.Palette
	asker *dialog.Asker
	ag    *agents.Controller
	hm    *hosts.Model
	fs    *files.Screen
	mode  *ui.Signal[string]
}

type fakeMotionFS struct {
	text string
}

func (f *fakeMotionFS) Call(method string, _ any, out any) error {
	switch method {
	case "fs.list":
		if dst, ok := out.(*proto.FSList); ok {
			*dst = proto.FSList{
				Dir:     "/src/rillmap",
				Entries: []proto.FSEntry{{Name: "cache.go"}},
			}
		}
	case "fs.read":
		if dst, ok := out.(*proto.FSRead); ok {
			*dst = proto.FSRead{Data: []byte(f.text)}
		}
	}
	return nil
}

func newStage7Rig(t *testing.T, reduceMotion bool) *stage7Rig {
	t.Helper()
	uiFamily := registerStageFonts(t)
	slot.Register(slot.Terminal, nil)
	slot.Register(slot.Browser, nil)
	cfg := config.DefaultConfig()
	st := store.New(noopCommander{})
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(motionState(1, false))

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
			StateAt: time.Now().Unix() - 30,
			Preview: "Rebuilding zoom 12 vector tiles",
		},
	})
	ag.NeedsCount.Set(1)
	ag.SetSeedConversation("\x00Rillmap\x00p2", []appui.Entry{
		{ID: "u1", Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Expire stale tiles on read."},
		{ID: "a1", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "Ready to update `cache.go` once TTL is chosen."},
	})
	ag.Select("\x00Rillmap\x00p2")

	hm := hosts.NewModel()
	hm.Reports.Set([]client.HostReport{
		{Host: "juniper-lab", Status: client.HostUp, DaemonVersion: "v0.14.0", RTTMillis: 2, Sessions: 2},
	})

	mockFS := &fakeMotionFS{text: "package tiles\n\nconst ttlSeconds = 3600\n"}
	fsc := files.NewScreen(files.ScreenOptions{
		LocalName: "This Mac",
		OnSaveFile: func(_, _, _, content string, _ bool) (string, string, error) {
			mockFS.text = content
			return "h2", "", nil
		},
	})
	fsc.Machines.Set([]files.MachineSource{{Host: "", Label: "This Mac", Root: "/src/rillmap", DisplayRoot: "~/rillmap", FS: mockFS}})
	fsc.OpenFile("/src/rillmap/cache.go")

	mode := ui.NewSignal("")
	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	pal.OS = "darwin"
	asker := dialog.NewAsker()

	sb := sidebar.New(st, sidebar.Options{
		Machine:           "This Mac",
		Search:            pal.Show,
		InboxCount:        ag.NeedsCount,
		Agents:            func() { mode.Set("agents") },
		AgentsOpen:        ui.NewMemo(func() bool { return mode.Get() == "agents" }),
		Files:             func() { mode.Set("files") },
		FilesOpen:         ui.NewMemo(func() bool { return mode.Get() == "files" }),
		Hosts:             hm,
		ShowWorkspaceMaps: true,
	})
	sh := shell.New(st, shell.Options{
		Sidebar:    sb.View,
		Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
		ModeActive: func() bool { return mode.Get() != "" },
		ModeTopBar: func() {
			ui.DynamicOn(mode.Get, func(m string) {
				if m == "files" {
					fsc.TopBar(st)
					return
				}
				ag.TopBar(st)
			})
		},
		ModeView: func() {
			ui.DynamicOn(mode.Get, func(m string) {
				if m == "files" {
					fsc.View()
					return
				}
				ag.View()
			})
		},
		StageActions:      true,
		ShowTrafficLights: true,
	})
	_ = actions.NewHandlers(reg, actions.Deps{Store: st, Sidebar: sh.SidebarShown, Palette: pal.Show})

	tt := ui.NewTesterWith(func() {
		ui.Current().Root().Style(s.Font(uiFamily))
		sh.View()
		pal.View()
		asker.View()
		dialog.Toasts()
	}, 1440, 900, ui.TesterOptions{
		Dark:         true,
		ReduceMotion: reduceMotion,
		Now:          time.Unix(1700000000, 0),
	})
	t.Cleanup(tt.Close)
	tt.Frame()
	return &stage7Rig{tt: tt, st: st, sh: sh, pal: pal, asker: asker, ag: ag, hm: hm, fs: fsc, mode: mode}
}

func motionStateSwapped() *proto.State {
	st := motionState(1, false)
	st.Sessions[0].Layout = &proto.Layout{
		Row:   true,
		Ratio: 0.72,
		A:     &proto.Layout{Pane: "p2"},
		B:     &proto.Layout{Pane: "p1"},
	}
	return st
}

func TestStage7PartAAllTransitionsInterruptsAndReducedMotion(t *testing.T) {
	outDir := os.Getenv("GUIOS2_STAGE7_OUT")

	t.Run("page-open-and-interrupt", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.mode.Set("agents")
		frames := captureStrip(t, r.tt, []time.Duration{55 * time.Millisecond, 55 * time.Millisecond, 110 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("page open did not animate")
		}
		r.mode.Set("")
		r.tt.Frame()
		r.tt.Advance(50 * time.Millisecond)
		r.mode.Set("files")
		r.tt.Frame()
		r.tt.Advance(220 * time.Millisecond)
		if !r.tt.HasText("cache.go") {
			t.Fatal("mid-flight page switch did not take over cleanly to Files")
		}
		saveMotionStrip(t, outDir, "strip-page-open.png", frames)

		red := newStage7Rig(t, true)
		red.mode.Set("agents")
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("page open animated under ReduceMotion")
		}
	})

	t.Run("pane-split-move-grow-close-and-interrupt", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.st.Apply(motionState(1, true))
		splitFrames := captureStrip(t, r.tt, []time.Duration{60 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(splitFrames[0], splitFrames[len(splitFrames)-1]) {
			t.Fatal("pane split did not animate")
		}
		r.st.Apply(motionStateSwapped())
		moveFrames := captureStrip(t, r.tt, []time.Duration{60 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(moveFrames[0], moveFrames[len(moveFrames)-1]) {
			t.Fatal("pane move/grow did not animate")
		}
		r.st.Apply(motionState(1, false))
		r.tt.Frame()
		r.tt.Advance(45 * time.Millisecond)
		r.st.Apply(motionState(1, true))
		r.tt.Frame()
		r.tt.Advance(200 * time.Millisecond)
		if !r.tt.HasText("Server") {
			t.Fatal("second layout change mid-animation did not take over at once")
		}
		saveMotionStrip(t, outDir, "strip-pane-split-move-grow.png", append(splitFrames, moveFrames...))

		red := newStage7Rig(t, true)
		red.st.Apply(motionState(1, true))
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("pane split animated under ReduceMotion")
		}
		red.st.Apply(motionStateSwapped())
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("pane move/grow animated under ReduceMotion")
		}
	})

	t.Run("card-working-needs-done", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.mode.Set("agents")
		r.ag.ViewMode.Set("board")
		r.tt.Frame()
		r.tt.Advance(220 * time.Millisecond)

		rows := append([]agents.Row(nil), r.ag.Rows.Peek()...)
		rows[1].Group = appui.GroupNeeds
		rows[1].State = dc.AgentNeedsInput
		rows[1].Preview = "Approve vector tile batch?"
		r.ag.Rows.Set(rows)
		fNeeds := captureStrip(t, r.tt, []time.Duration{60 * time.Millisecond, 140 * time.Millisecond})

		rows2 := append([]agents.Row(nil), rows...)
		rows2[1].Group = appui.GroupDone
		rows2[1].State = "done"
		rows2[1].Preview = "Finished zoom 12 tiles"
		r.ag.Rows.Set(rows2)
		fDone := captureStrip(t, r.tt, []time.Duration{60 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(fNeeds[0], fNeeds[len(fNeeds)-1]) && rgbaEqual(fDone[0], fDone[len(fDone)-1]) {
			t.Fatal("board card column move did not animate")
		}
		saveMotionStrip(t, outDir, "strip-card-columns.png", append(fNeeds, fDone...))

		red := newStage7Rig(t, true)
		red.mode.Set("agents")
		red.ag.ViewMode.Set("board")
		red.tt.Frame()
		rowsR := append([]agents.Row(nil), red.ag.Rows.Peek()...)
		rowsR[1].Group = appui.GroupDone
		rowsR[1].State = "done"
		red.ag.Rows.Set(rowsR)
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("board card move animated under ReduceMotion")
		}
	})

	t.Run("sheet-open-and-interrupt", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.asker.Ask(dialog.Ask{Title: "Save this layout", Detail: "Store the panes of this session.", Action: "Save", Placeholder: "Name"})
		frames := captureStrip(t, r.tt, []time.Duration{55 * time.Millisecond, 130 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("sheet open did not animate")
		}
		r.asker.Shown.Set(nil)
		r.tt.Frame()
		r.tt.Advance(40 * time.Millisecond)
		r.pal.ShowWith("split")
		r.tt.Frame()
		r.tt.Advance(200 * time.Millisecond)
		if !r.pal.Open.Peek() {
			t.Fatal("palette did not take over cleanly while sheet was closing")
		}
		saveMotionStrip(t, outDir, "strip-sheet-open.png", frames)

		red := newStage7Rig(t, true)
		red.asker.Ask(dialog.Ask{Title: "Save this layout", Action: "Save"})
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("sheet open animated under ReduceMotion")
		}
	})

	t.Run("sidebar-fold-and-interrupt", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.sh.SidebarShown.Set(false)
		foldFrames := captureStrip(t, r.tt, []time.Duration{55 * time.Millisecond, 130 * time.Millisecond})
		if rgbaEqual(foldFrames[0], foldFrames[len(foldFrames)-1]) {
			t.Fatal("sidebar fold did not animate")
		}
		r.sh.SidebarShown.Set(true)
		r.tt.Frame()
		r.tt.Advance(45 * time.Millisecond)
		r.sh.SidebarShown.Set(false)
		r.tt.Frame()
		r.tt.Advance(200 * time.Millisecond)
		if r.sh.SidebarShown.Peek() {
			t.Fatal("sidebar interrupt did not settle folded")
		}
		saveMotionStrip(t, outDir, "strip-sidebar-fold.png", foldFrames)

		red := newStage7Rig(t, true)
		red.sh.SidebarShown.Set(false)
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("sidebar fold animated under ReduceMotion")
		}
	})

	t.Run("answer-sent", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.mode.Set("agents")
		r.tt.Frame()
		r.tt.Advance(220 * time.Millisecond)

		rows := append([]agents.Row(nil), r.ag.Rows.Peek()...)
		rows[0].Group = appui.GroupWorking
		rows[0].State = dc.AgentWorking
		rows[0].Item = nil
		r.ag.Rows.Set(rows)
		r.ag.StatusText.Set("Answer sent.")
		frames := captureStrip(t, r.tt, []time.Duration{55 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("answer sent did not animate")
		}
		saveMotionStrip(t, outDir, "strip-answer-sent.png", frames)

		red := newStage7Rig(t, true)
		red.mode.Set("agents")
		red.tt.Frame()
		rowsR := append([]agents.Row(nil), red.ag.Rows.Peek()...)
		rowsR[0].Group = appui.GroupWorking
		rowsR[0].Item = nil
		red.ag.Rows.Set(rowsR)
		red.ag.StatusText.Set("Answer sent.")
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("answer sent animated under ReduceMotion")
		}
	})

	t.Run("file-saved", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.mode.Set("files")
		r.tt.Frame()
		r.tt.Advance(220 * time.Millisecond)
		r.fs.StartEdit()
		r.fs.SetEditText("package tiles\n\nconst ttlSeconds = 7200\n")
		r.tt.Frame()
		r.tt.Advance(180 * time.Millisecond)

		r.fs.KeepMine()
		stageWaitUntil(t, r.tt, 2*time.Second, "save status applied", func() bool {
			return r.fs.Status.Peek() != ""
		})
		frames := captureStrip(t, r.tt, []time.Duration{50 * time.Millisecond, 130 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("file save did not animate")
		}
		saveMotionStrip(t, outDir, "strip-file-saved.png", frames)

		red := newStage7Rig(t, true)
		red.mode.Set("files")
		red.tt.Frame()
		red.fs.StartEdit()
		red.fs.SetEditText("package tiles\n\nconst ttlSeconds = 7200\n")
		red.tt.Frame()
		red.fs.KeepMine()
		stageWaitUntil(t, red.tt, 2*time.Second, "reduced motion save status", func() bool {
			return red.fs.Status.Peek() != ""
		})
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("file save animated under ReduceMotion")
		}
	})

	t.Run("machine-drop-and-return", func(t *testing.T) {
		r := newStage7Rig(t, false)
		r.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUnreachable, Reason: "Connection timed out."},
		})
		dropFrames := captureStrip(t, r.tt, []time.Duration{60 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(dropFrames[0], dropFrames[len(dropFrames)-1]) {
			t.Fatal("machine drop did not animate")
		}
		r.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUp, DaemonVersion: "v0.14.0", RTTMillis: 2, Sessions: 2},
		})
		backFrames := captureStrip(t, r.tt, []time.Duration{60 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(backFrames[0], backFrames[len(backFrames)-1]) {
			t.Fatal("machine reconnect did not animate")
		}
		saveMotionStrip(t, outDir, "strip-machine-drop.png", append(dropFrames, backFrames...))

		red := newStage7Rig(t, true)
		red.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUnreachable, Reason: "Connection timed out."},
		})
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("machine drop animated under ReduceMotion")
		}
	})

	if filmDir := os.Getenv("GUIOS2_STAGE7_FILMS"); filmDir != "" {
		generateStage7Films(t, filmDir)
	}
}

func buildBalancedTree(ids []string, row bool) *proto.Layout {
	if len(ids) == 1 {
		return &proto.Layout{Pane: ids[0]}
	}
	mid := len(ids) / 2
	return &proto.Layout{
		Row:   row,
		Ratio: 0.5,
		A:     buildBalancedTree(ids[:mid], !row),
		B:     buildBalancedTree(ids[mid:], !row),
	}
}

func TestStage7PartAMotion30PanesUnder8ms(t *testing.T) {
	slot.Register(slot.Terminal, nil)
	slot.Register(slot.Browser, nil)
	st := store.New(noopCommander{})
	st.Conn.Set(store.Conn{Phase: store.Connected})

	const paneCount = 30
	panes := make([]proto.Pane, paneCount)
	ids := make([]string, paneCount)
	for i := range paneCount {
		id := fmt.Sprintf("p%02d", i+1)
		ids[i] = id
		panes[i] = proto.Pane{ID: id, Title: fmt.Sprintf("pane-%02d", i+1), Process: "zsh", Shell: "zsh", Dir: "/src/proj", Status: proto.Idle}
	}
	treeA := buildBalancedTree(ids, true)
	treeB := buildBalancedTree(ids, true)
	treeB.Ratio = 0.62

	stateWith := func(tr *proto.Layout) *proto.State {
		return &proto.State{
			Viewed: "s30",
			Sessions: []proto.Session{{
				ID: "s30", Name: "thirty", Project: "load", Workspace: 1, Focus: ids[0],
				Workspaces: []proto.Workspace{{N: 1, Name: "Main", Panes: paneCount, PaneIDs: ids, Focus: ids[0], Layout: tr}},
				Panes:      panes, Pane: panes[0], Layout: tr,
			}},
		}
	}
	st.Apply(stateWith(treeA))

	cfg := config.DefaultConfig()
	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	sb := sidebar.New(st, sidebar.Options{Machine: "This Mac", Search: pal.Show})
	sh := shell.New(st, shell.Options{Sidebar: sb.View})

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		sh.View()
		pal.View()
	}, 1440, 900, ui.TesterOptions{Dark: true, Now: time.Unix(1700000000, 0)})
	t.Cleanup(tt.Close)
	tt.Frame()

	st.Apply(stateWith(treeB))
	tt.Advance(220 * time.Millisecond)
	st.Apply(stateWith(treeA))
	tt.Advance(220 * time.Millisecond)

	runtime.GC()
	st.Apply(stateWith(treeB))
	sh.SidebarShown.Set(false)
	var durs []time.Duration
	var maxDur time.Duration
	for range 12 {
		t0 := time.Now()
		tt.Advance(16 * time.Millisecond)
		d := time.Since(t0)
		durs = append(durs, d)
		if d > maxDur {
			maxDur = d
		}
	}
	med := medianMs(durs)
	maxMs := float64(maxDur.Microseconds()) / 1000.0
	t.Logf("stage7_parta_30_panes_motion: median=%.2f ms/frame, p95=%.2f ms/frame, max=%.2f ms/frame", med, p95Ms(durs), maxMs)
	if med >= 8.0 {
		t.Fatalf("30-pane animated frame median %.2f ms exceeded 8 ms budget", med)
	}
	_ = image.Rect(0, 0, 1, 1)
}
