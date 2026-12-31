//go:build linux || darwin

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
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
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	filmWidth  = 1920
	filmHeight = 1200
	filmFPS    = 60
	filmStep   = time.Second / filmFPS
)

type filmWriter struct {
	t      *testing.T
	dir    string
	name   string
	mp4    string
	slow   string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	frames int
}

func startFilm(t *testing.T, dir, name string) *filmWriter {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mp4 := filepath.Join(dir, name+".mp4")
	slow := filepath.Join(dir, name+"-4x.mp4")
	cmd := exec.Command("ffmpeg",
		"-y", "-loglevel", "error",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", filmWidth, filmHeight),
		"-r", fmt.Sprintf("%d", filmFPS),
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-crf", "18",
		"-preset", "veryfast",
		"-movflags", "+faststart",
		mp4,
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("ffmpeg pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("ffmpeg start: %v", err)
	}
	return &filmWriter{t: t, dir: dir, name: name, mp4: mp4, slow: slow, cmd: cmd, stdin: stdin}
}

func (fw *filmWriter) WriteFrame(tt *ui.Tester) {
	fw.t.Helper()
	img := tt.Image()
	if img.Bounds().Dx() != filmWidth || img.Bounds().Dy() != filmHeight {
		fw.t.Fatalf("film %s frame size %dx%d, want %dx%d", fw.name, img.Bounds().Dx(), img.Bounds().Dy(), filmWidth, filmHeight)
	}
	if _, err := fw.stdin.Write(img.Pix); err != nil {
		fw.t.Fatalf("ffmpeg write frame %d: %v", fw.frames, err)
	}
	fw.frames++
}

func (fw *filmWriter) Close() {
	fw.t.Helper()
	_ = fw.stdin.Close()
	if err := fw.cmd.Wait(); err != nil {
		fw.t.Fatalf("ffmpeg encode %s: %v", fw.name, err)
	}
	slowCmd := exec.Command("ffmpeg",
		"-y", "-loglevel", "error",
		"-i", fw.mp4,
		"-filter:v", "setpts=4.0*PTS",
		"-r", fmt.Sprintf("%d", filmFPS),
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-crf", "18",
		"-preset", "veryfast",
		"-movflags", "+faststart",
		fw.slow,
	)
	if out, err := slowCmd.CombinedOutput(); err != nil {
		fw.t.Fatalf("ffmpeg 4x slow %s: %v (%s)", fw.name, err, string(out))
	}
}

type liveFilmRig struct {
	stage7Rig
	pipes map[string]*echoPipe
	terms map[string]*terminal.Terminal
	tick  int
}

func newLiveFilmRig(t *testing.T) *liveFilmRig {
	t.Helper()
	uiFamily := registerStageFonts(t)
	set := settings.Default()
	lTheme, dTheme := term.Themes("", "")

	pipes := map[string]*echoPipe{}
	terms := map[string]*terminal.Terminal{}
	seed := map[string]string{
		"p1": "\x1b[1;38;2;196;167;231m~/rillmap\x1b[0m \x1b[1;38;2;122;212;198m(main)\x1b[0m $ git status -sb\r\n" +
			"\x1b[1;38;2;126;224;142m## main...origin/main\x1b[0m\r\n" +
			"\x1b[1;38;2;246;193;119m M\x1b[0m \x1b[38;2;235;233;250minternal/tiles/cache.go\x1b[0m\r\n" +
			"\x1b[1;38;2;246;193;119m M\x1b[0m \x1b[38;2;235;233;250minternal/tiles/cache_test.go\x1b[0m\r\n" +
			"\x1b[1;38;2;126;224;142m A\x1b[0m \x1b[38;2;235;233;250minternal/tiles/evict.go\x1b[0m\r\n\r\n" +
			"\x1b[1;38;2;196;167;231m~/rillmap\x1b[0m \x1b[1;38;2;122;212;198m(main)\x1b[0m $ git diff --stat\r\n" +
			" internal/tiles/cache.go      | 14 \x1b[1;38;2;126;224;142m+++++++++++\x1b[1;38;2;243;139;168m---\x1b[0m\r\n" +
			" internal/tiles/cache_test.go | 20 \x1b[1;38;2;126;224;142m++++++++++++++++++++\x1b[0m\r\n" +
			" internal/tiles/evict.go      | 17 \x1b[1;38;2;126;224;142m+++++++++++++++++\x1b[0m\r\n" +
			" 3 files changed, \x1b[1;38;2;126;224;142m48 insertions(+)\x1b[0m, \x1b[1;38;2;243;139;168m3 deletions(-)\x1b[0m\r\n\r\n" +
			"\x1b[1;38;2;196;167;231m~/rillmap\x1b[0m \x1b[1;38;2;122;212;198m(main)\x1b[0m $ ",
		"p2": "\x1b[1;38;2;122;212;198m=== RUN\x1b[0m   TestTileCacheTTL\r\n" +
			"\x1b[1;38;2;126;224;142m--- PASS:\x1b[0m TestTileCacheTTL \x1b[38;2;140;143;170m(0.01s)\x1b[0m\r\n" +
			"\x1b[1;38;2;122;212;198m=== RUN\x1b[0m   TestTileCacheEvictLRU\r\n" +
			"\x1b[1;38;2;126;224;142m--- PASS:\x1b[0m TestTileCacheEvictLRU \x1b[38;2;140;143;170m(0.02s)\x1b[0m\r\n" +
			"\x1b[1;38;2;122;212;198m=== RUN\x1b[0m   TestVectorShardLookup\r\n" +
			"\x1b[1;38;2;126;224;142m--- PASS:\x1b[0m TestVectorShardLookup \x1b[38;2;140;143;170m(0.03s)\x1b[0m\r\n" +
			"\x1b[1;38;2;122;212;198m=== RUN\x1b[0m   TestConcurrentReadWrite\r\n" +
			"\x1b[1;38;2;126;224;142m--- PASS:\x1b[0m TestConcurrentReadWrite \x1b[38;2;140;143;170m(0.04s)\x1b[0m\r\n" +
			"\x1b[1;38;2;20;24;20;48;2;126;224;142m PASS \x1b[0m \x1b[1;38;2;126;224;142mok\x1b[0m  github.com/rillmap/internal/tiles  \x1b[38;2;122;212;198m0.142s\x1b[0m\r\n" +
			"\x1b[38;2;130;132;158mwatching for changes...\x1b[0m\r\n",
		"p3": "\x1b[38;2;122;212;198m14:32:01\x1b[0m \x1b[1;38;2;126;224;142mINFO\x1b[0m tile-server listening on \x1b[1;38;2;196;167;231mhttp://127.0.0.1:4040\x1b[0m\r\n" +
			"\x1b[38;2;122;212;198m14:32:02\x1b[0m \x1b[1;38;2;126;224;142m200\x1b[0m GET \x1b[38;2;235;233;250m/tiles/12/4096/8.png\x1b[0m  \x1b[38;2;126;224;142mcache=hit\x1b[0m  \x1b[38;2;140;143;170m1.2ms\x1b[0m\r\n" +
			"\x1b[38;2;122;212;198m14:32:02\x1b[0m \x1b[1;38;2;126;224;142m200\x1b[0m GET \x1b[38;2;235;233;250m/tiles/12/4097/8.png\x1b[0m  \x1b[38;2;126;224;142mcache=hit\x1b[0m  \x1b[38;2;140;143;170m1.1ms\x1b[0m\r\n" +
			"\x1b[38;2;122;212;198m14:32:03\x1b[0m \x1b[1;38;2;246;193;119m200\x1b[0m GET \x1b[38;2;235;233;250m/tiles/14/8192/5.mvt\x1b[0m  \x1b[38;2;246;193;119mcache=miss\x1b[0m \x1b[38;2;140;143;170m9.4ms\x1b[0m\r\n" +
			"\x1b[38;2;122;212;198m14:32:03\x1b[0m \x1b[1;38;2;126;224;142m200\x1b[0m GET \x1b[38;2;235;233;250m/tiles/14/8192/5.mvt\x1b[0m  \x1b[38;2;126;224;142mcache=hit\x1b[0m  \x1b[38;2;140;143;170m0.8ms\x1b[0m\r\n",
	}
	for _, id := range []string{"p1", "p2", "p3"} {
		p := newEchoPipe()
		pipes[id] = p
		t.Cleanup(func() { _ = p.Close() })
		tm, err := terminal.New(terminal.Options{
			Font:      term.Font(set),
			Theme:     lTheme,
			DarkTheme: dTheme,
			Conn:      p,
		})
		if err != nil {
			t.Fatalf("terminal.New %s: %v", id, err)
		}
		tm.Resize(100, 32)
		_, _ = p.in.Write([]byte(seed[id]))
		terms[id] = tm
		t.Cleanup(func() { _ = tm.Close() })
	}

	slot.Register(slot.Terminal, func(sp slot.Pane) {
		slot.Header(sp)
		if tm, ok := terms[sp.Pane.ID]; ok {
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(8, 12)).Children(func() {
				terminal.View(tm).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
			return
		}
		ui.Box().Style(s.Grow(1), s.Width(s.Fill))
	})
	t.Cleanup(func() { slot.Register(slot.Terminal, nil) })
	slot.Register(slot.Browser, nil)

	cfg := config.DefaultConfig()
	st := store.New(noopCommander{})
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(motionState(1, true))

	now := time.Now()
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
			StateAt: now.Add(-2 * time.Minute).UnixNano(),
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
			StateAt: now.Add(-45 * time.Second).UnixNano(),
			Preview: "Rebuilding zoom 12 vector tiles for EU",
		},
		{
			Key:     "juniper-lab\x00Rillmap\x00p4",
			Host:    "juniper-lab",
			Machine: "juniper-lab",
			Session: "Rillmap",
			Window:  "p4",
			Name:    "font-atlas",
			Harness: "claude",
			Group:   appui.GroupDone,
			State:   "done",
			StateAt: 0,
			Preview: "Packed CJK SDF glyph atlas (9.8 MB)",
		},
	})
	ag.NeedsCount.Set(1)
	ag.SetSeedConversation("\x00Rillmap\x00p2", []appui.Entry{
		{ID: "u1", At: now.Add(-3 * time.Minute).UnixNano(), Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Expire stale tiles on read and add a test."},
		{ID: "a1", At: now.Add(-1 * time.Minute).UnixNano(), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "Ready to update `cache.go` once the preview TTL is chosen."},
	})
	ag.Select("\x00Rillmap\x00p2")

	hm := hosts.NewModel()
	hm.Reports.Set([]client.HostReport{
		{Host: "juniper-lab", Status: client.HostUp, DaemonVersion: "v0.14.0", RTTMillis: 2, Sessions: 2},
	})

	mockFS := &fakeMotionFS{text: "package tiles\n\nimport \"time\"\n\nconst (\n\tmaxEntries = 4096\n\tttlSeconds = 3600\n)\n\nfunc ExpiresAt(now time.Time) time.Time {\n\treturn now.Add(ttlSeconds * time.Second)\n}\n"}
	fsc := files.NewScreen(files.ScreenOptions{
		LocalName: "This Mac",
		MonoFont:  "JetBrainsMono Nerd Font Mono",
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
	}, filmWidth, filmHeight, ui.TesterOptions{
		Dark: true,
		Now:  time.Unix(1700000000, 0),
	})
	t.Cleanup(tt.Close)
	for range 5 {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	return &liveFilmRig{
		stage7Rig: stage7Rig{tt: tt, st: st, sh: sh, pal: pal, asker: asker, ag: ag, hm: hm, fs: fsc, mode: mode},
		pipes:     pipes,
		terms:     terms,
	}
}

func (r *liveFilmRig) step(fw *filmWriter, n int) {
	r.tt.Frame()
	for i := range n {
		if i > 0 {
			r.tt.Advance(filmStep)
		}
		r.tick++
		if r.tick%12 == 0 {
			if p := r.pipes["p3"]; p != nil {
				line := fmt.Sprintf("\x1b[38;2;122;212;198m14:32:%02d\x1b[0m \x1b[1;38;2;126;224;142m200\x1b[0m GET \x1b[38;2;235;233;250m/tiles/12/%d/8.png\x1b[0m  \x1b[38;2;126;224;142mcache=hit\x1b[0m  \x1b[38;2;140;143;170m1.%dms\x1b[0m\r\n",
					(4+r.tick/12)%60, 4100+r.tick, r.tick%9)
				_, _ = p.in.Write([]byte(line))
			}
		}
		fw.WriteFrame(r.tt)
	}
}

func generateStage7Films(t *testing.T, dir string) {
	t.Helper()

	t.Run("film-01-page-open", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "01-page-open")
		r.step(fw, 18)
		r.mode.Set("agents")
		r.step(fw, 24)
		r.mode.Set("")
		r.step(fw, 4)
		r.mode.Set("files")
		r.step(fw, 24)
		r.mode.Set("")
		r.step(fw, 20)
		fw.Close()
	})

	t.Run("film-02-pane-split-move-grow", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.st.Apply(motionState(1, false))
		r.tt.Advance(240 * time.Millisecond)
		fw := startFilm(t, dir, "02-pane-split-move-grow")
		r.step(fw, 16)
		r.st.Apply(motionState(1, true))
		r.step(fw, 24)
		r.st.Apply(motionStateSwapped())
		r.step(fw, 24)
		r.st.Apply(motionState(1, false))
		r.step(fw, 20)
		fw.Close()
	})

	t.Run("film-03-card-columns", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.mode.Set("agents")
		r.ag.ViewMode.Set("board")
		r.tt.Advance(240 * time.Millisecond)
		fw := startFilm(t, dir, "03-card-columns")
		r.step(fw, 18)
		rows1 := append([]agents.Row(nil), r.ag.Rows.Peek()...)
		rows1[1].Group = appui.GroupNeeds
		rows1[1].State = dc.AgentNeedsInput
		rows1[1].Preview = "Approve vector tile batch for EU?"
		r.ag.Rows.Set(rows1)
		r.step(fw, 26)
		rows2 := append([]agents.Row(nil), rows1...)
		rows2[1].Group = appui.GroupDone
		rows2[1].State = "done"
		rows2[1].Preview = "Finished zoom 12 vector tiles"
		r.ag.Rows.Set(rows2)
		r.step(fw, 26)
		fw.Close()
	})

	t.Run("film-04-sheet-open", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "04-sheet-open")
		r.step(fw, 16)
		r.asker.Ask(dialog.Ask{Title: "Save this layout", Detail: "Store the panes of this session.", Action: "Save", Placeholder: "Name"})
		r.step(fw, 24)
		r.asker.Shown.Set(nil)
		r.step(fw, 4)
		r.pal.ShowWith("split")
		r.step(fw, 24)
		r.pal.Open.Set(false)
		r.step(fw, 18)
		fw.Close()
	})

	t.Run("film-05-sidebar-fold", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "05-sidebar-fold")
		r.step(fw, 16)
		r.sh.SidebarShown.Set(false)
		r.step(fw, 24)
		r.sh.SidebarShown.Set(true)
		r.step(fw, 24)
		fw.Close()
	})

	t.Run("film-06-answer-sent", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.mode.Set("agents")
		r.tt.Advance(240 * time.Millisecond)
		fw := startFilm(t, dir, "06-answer-sent")
		r.step(fw, 18)
		r.ag.SelectedOption.Set(1)
		r.step(fw, 12)
		rows := append([]agents.Row(nil), r.ag.Rows.Peek()...)
		rows[0].Group = appui.GroupWorking
		rows[0].State = dc.AgentWorking
		rows[0].Item = nil
		r.ag.Rows.Set(rows)
		r.ag.NeedsCount.Set(0)
		r.ag.StatusText.Set("Answer sent.")
		r.step(fw, 28)
		fw.Close()
	})

	t.Run("film-07-file-saved", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.mode.Set("files")
		r.tt.Advance(240 * time.Millisecond)
		r.fs.StartEdit()
		r.fs.SetEditText("package tiles\n\nimport \"time\"\n\nconst (\n\tmaxEntries = 8192\n\tttlSeconds = 7200\n)\n\nfunc ExpiresAt(now time.Time) time.Time {\n\treturn now.Add(ttlSeconds * time.Second)\n}\n")
		r.tt.Advance(200 * time.Millisecond)
		fw := startFilm(t, dir, "07-file-saved")
		r.step(fw, 18)
		r.fs.KeepMine()
		stageWaitUntil(t, r.tt, 2*time.Second, "save finished", func() bool {
			return r.fs.Status.Peek() != ""
		})
		r.step(fw, 28)
		fw.Close()
	})

	t.Run("film-08-machine-drop", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "08-machine-drop")
		r.step(fw, 16)
		r.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUnreachable, Reason: "Connection timed out."},
		})
		r.step(fw, 28)
		r.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUp, DaemonVersion: "v0.14.0", RTTMillis: 2, Sessions: 2},
		})
		r.step(fw, 28)
		fw.Close()
	})
}
