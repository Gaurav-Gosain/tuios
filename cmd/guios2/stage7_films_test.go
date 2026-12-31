//go:build linux || darwin

package main

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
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
	buf    []byte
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
	return &filmWriter{
		t: t, dir: dir, name: name, mp4: mp4, slow: slow, cmd: cmd, stdin: stdin,
		buf: make([]byte, filmWidth*filmHeight*4),
	}
}

func (fw *filmWriter) WriteFrameWithCursor(tt *ui.Tester, pt ui.Point, pressed bool, ripple float32) {
	fw.t.Helper()
	img := tt.Image()
	if img.Bounds().Dx() != filmWidth || img.Bounds().Dy() != filmHeight {
		fw.t.Fatalf("film %s frame size %dx%d, want %dx%d", fw.name, img.Bounds().Dx(), img.Bounds().Dy(), filmWidth, filmHeight)
	}
	copy(fw.buf, img.Pix)
	frame := &image.RGBA{Pix: fw.buf, Stride: filmWidth * 4, Rect: image.Rect(0, 0, filmWidth, filmHeight)}
	drawFilmPointer(frame, pt.X, pt.Y, pressed, ripple)
	if _, err := fw.stdin.Write(fw.buf); err != nil {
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

func blendPixel(img *image.RGBA, x, y int, c color.NRGBA) {
	if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() || c.A == 0 {
		return
	}
	i := y*img.Stride + x*4
	sa := uint32(c.A)
	da := 255 - sa
	img.Pix[i+0] = uint8((uint32(c.R)*sa + uint32(img.Pix[i+0])*da) / 255)
	img.Pix[i+1] = uint8((uint32(c.G)*sa + uint32(img.Pix[i+1])*da) / 255)
	img.Pix[i+2] = uint8((uint32(c.B)*sa + uint32(img.Pix[i+2])*da) / 255)
	img.Pix[i+3] = 255
}

func pointInPoly(px, py float32, poly [][2]float32) bool {
	inside := false
	j := len(poly) - 1
	for i := range poly {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func distToSeg(px, py, ax, ay, bx, by float32) float32 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return float32(math.Hypot(float64(px-ax), float64(py-ay)))
	}
	t := ((px-ax)*dx + (py-ay)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return float32(math.Hypot(float64(px-(ax+t*dx)), float64(py-(ay+t*dy))))
}

func distToPolyEdge(px, py float32, poly [][2]float32) float32 {
	best := float32(1e9)
	j := len(poly) - 1
	for i := range poly {
		if d := distToSeg(px, py, poly[j][0], poly[j][1], poly[i][0], poly[i][1]); d < best {
			best = d
		}
		j = i
	}
	return best
}

func drawFilmPointer(img *image.RGBA, x, y float32, pressed bool, ripple float32) {
	if pressed {
		drawClickRing(img, x, y, 16, 110)
	} else if ripple > 0 {
		r := 12 + (1-ripple)*26
		a := uint8(ripple * 170)
		drawClickRing(img, x, y, r, a)
	}
	scale := float32(1.0)
	if pressed {
		scale = 0.90
	}
	raw := [][2]float32{
		{0, 0},
		{0, 26},
		{6.2, 20.4},
		{10.8, 29.8},
		{14.2, 28.2},
		{9.6, 18.8},
		{18.2, 18.8},
	}
	poly := make([][2]float32, len(raw))
	shadow := make([][2]float32, len(raw))
	for i, v := range raw {
		poly[i] = [2]float32{x + v[0]*scale, y + v[1]*scale}
		shadow[i] = [2]float32{x + v[0]*scale + 2.0, y + v[1]*scale + 3.0}
	}
	x0, y0 := int(x)-6, int(y)-6
	x1, y1 := int(x)+28, int(y)+38
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			fx, fy := float32(px)+0.5, float32(py)+0.5
			if pointInPoly(fx, fy, shadow) {
				blendPixel(img, px, py, color.NRGBA{0, 0, 0, 72})
			} else if d := distToPolyEdge(fx, fy, shadow); d < 2.2 {
				a := uint8((1 - d/2.2) * 52)
				blendPixel(img, px, py, color.NRGBA{0, 0, 0, a})
			}
			in := pointInPoly(fx, fy, poly)
			ed := distToPolyEdge(fx, fy, poly)
			switch {
			case in && ed >= 1.5:
				if pressed {
					blendPixel(img, px, py, color.NRGBA{139, 92, 246, 255})
				} else {
					blendPixel(img, px, py, color.NRGBA{22, 22, 28, 255})
				}
			case in || ed <= 1.8:
				alpha := uint8(255)
				if !in && ed > 1.0 {
					alpha = uint8(max(0, 1-(ed-1.0)/0.8) * 255)
				}
				blendPixel(img, px, py, color.NRGBA{255, 255, 255, alpha})
			}
		}
	}
}

func drawClickRing(img *image.RGBA, cx, cy, radius float32, alpha uint8) {
	r0 := int(radius) + 4
	x0, y0 := int(cx)-r0, int(cy)-r0
	x1, y1 := int(cx)+r0, int(cy)+r0
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			d := float32(math.Hypot(float64(float32(px)+0.5-cx), float64(float32(py)+0.5-cy)))
			diff := float32(math.Abs(float64(d - radius)))
			if diff < 2.4 {
				a := uint8(float32(alpha) * (1 - diff/2.4))
				blendPixel(img, px, py, color.NRGBA{167, 139, 250, a})
			} else if d < radius {
				fillA := uint8(float32(alpha) * 0.14)
				blendPixel(img, px, py, color.NRGBA{167, 139, 250, fillA})
			}
		}
	}
}

type filmCommander struct {
	onSplit func()
	onEqual func()
}

func (f *filmCommander) Go(method string, _ any, cb func(error)) {
	switch method {
	case "split":
		if f.onSplit != nil {
			f.onSplit()
		}
	case "arrange":
		if f.onEqual != nil {
			f.onEqual()
		}
	}
	if cb != nil {
		cb(nil)
	}
}

func (f *filmCommander) Call(method string, params any, _ any) error {
	f.Go(method, params, nil)
	return nil
}

type liveFilmRig struct {
	stage7Rig
	pipes   map[string]*echoPipe
	terms   map[string]*terminal.Terminal
	tick    int
	cursor  ui.Point
	pressed bool
	ripple  float32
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
			"\x1b[1;38;2;196;167;231m~/rillmap\x1b[0m \x1b[1;38;2;122;212;198m(main)\x1b[0m $ go test -race ./internal/tiles\r\n",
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
	cmd := &filmCommander{}
	st := store.New(cmd)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(motionState(1, true))
	cmd.onSplit = func() { st.Apply(motionState(1, true)) }
	cmd.onEqual = func() { st.Apply(motionStateSwapped()) }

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

	mode := ui.NewSignal("")
	mockFS := &fakeMotionFS{text: "package tiles\n\nimport \"time\"\n\nconst (\n\tmaxEntries = 4096\n\tttlSeconds = 3600\n)\n\nfunc ExpiresAt(now time.Time) time.Time {\n\treturn now.Add(ttlSeconds * time.Second)\n}\n"}
	fsc := files.NewScreen(files.ScreenOptions{
		LocalName: "This Mac",
		MonoFont:  "JetBrainsMono Nerd Font Mono",
		OnBack:    func() { mode.Set("") },
		OnSaveFile: func(_, _, _, content string, _ bool) (string, string, error) {
			mockFS.text = content
			return "h2", "", nil
		},
	})
	fsc.Machines.Set([]files.MachineSource{{Host: "", Label: "This Mac", Root: "/src/rillmap", DisplayRoot: "~/rillmap", FS: mockFS}})
	fsc.OpenFile("/src/rillmap/cache.go")

	ag.OnBack = func() { mode.Set("") }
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
	rig := &liveFilmRig{
		stage7Rig: stage7Rig{tt: tt, st: st, sh: sh, pal: pal, asker: asker, ag: ag, hm: hm, fs: fsc, mode: mode},
		pipes:     pipes,
		terms:     terms,
		cursor:    ui.Point{X: 960, Y: 540},
	}
	tt.MoveTo(rig.cursor)
	tt.Frame()
	return rig
}

func (r *liveFilmRig) findPoint(label string, fallback ui.Point) ui.Point {
	r.tt.Frame()
	if info, ok := r.tt.AccessNamed(label); ok && info.Bounds.W > 0 && info.Bounds.H > 0 {
		return ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2}
	}
	if rect, ok := r.tt.Find(label); ok && rect.W > 0 && rect.H > 0 {
		return ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
	}
	return fallback
}

func (r *liveFilmRig) feedTerminals() {
	r.tick++
	if r.tick%7 == 0 {
		if p := r.pipes["p3"]; p != nil {
			kind := "\x1b[38;2;126;224;142mcache=hit\x1b[0m "
			lat := fmt.Sprintf("1.%dms", r.tick%9)
			if r.tick%28 == 0 {
				kind = "\x1b[38;2;246;193;119mcache=miss\x1b[0m"
				lat = "7.4ms"
			}
			line := fmt.Sprintf("\x1b[38;2;122;212;198m14:32:%02d\x1b[0m \x1b[1;38;2;126;224;142m200\x1b[0m GET \x1b[38;2;235;233;250m/tiles/12/%d/8.png\x1b[0m  %s \x1b[38;2;140;143;170m%s\x1b[0m\r\n",
				(4+r.tick/7)%60, 4100+r.tick, kind, lat)
			_, _ = p.in.Write([]byte(line))
		}
	}
	if r.tick%15 == 0 {
		if p := r.pipes["p2"]; p != nil {
			names := []string{"TestTileEvictUnderLoad", "TestShardReadLock", "TestCacheExpiryBoundary", "TestPrefetchNeighbor"}
			name := names[(r.tick/15)%len(names)]
			line := fmt.Sprintf("\x1b[1;38;2;126;224;142m--- PASS:\x1b[0m %s \x1b[38;2;140;143;170m(0.0%ds)\x1b[0m\r\n", name, 1+(r.tick%5))
			_, _ = p.in.Write([]byte(line))
		}
	}
	if r.tick%22 == 0 {
		if p := r.pipes["p1"]; p != nil {
			line := fmt.Sprintf("\x1b[1;38;2;126;224;142mok\x1b[0m  \x1b[38;2;235;233;250mgithub.com/rillmap/internal/tiles\x1b[0m  \x1b[38;2;122;212;198m0.%03ds\x1b[0m\r\n", 118+(r.tick%40))
			_, _ = p.in.Write([]byte(line))
		}
	}
}

func (r *liveFilmRig) step(fw *filmWriter, n int) {
	for i := range n {
		if i > 0 || fw.frames > 0 {
			r.tt.Advance(filmStep)
		} else {
			r.tt.Frame()
		}
		r.feedTerminals()
		if r.ripple > 0 {
			r.ripple -= 1.0 / 12.0
			if r.ripple < 0 {
				r.ripple = 0
			}
		}
		fw.WriteFrameWithCursor(r.tt, r.cursor, r.pressed, r.ripple)
	}
}

func (r *liveFilmRig) glideTo(fw *filmWriter, dst ui.Point, frames int) {
	src := r.cursor
	if frames < 1 {
		frames = 1
	}
	for i := 1; i <= frames; i++ {
		t := float32(i) / float32(frames)
		ease := 1 - (1-t)*(1-t)*(1-t)
		r.cursor = ui.Point{
			X: src.X + (dst.X-src.X)*ease,
			Y: src.Y + (dst.Y-src.Y)*ease,
		}
		r.tt.MoveTo(r.cursor)
		r.tt.Advance(filmStep)
		r.feedTerminals()
		if r.ripple > 0 {
			r.ripple -= 1.0 / 12.0
			if r.ripple < 0 {
				r.ripple = 0
			}
		}
		fw.WriteFrameWithCursor(r.tt, r.cursor, r.pressed, r.ripple)
	}
}

func (r *liveFilmRig) hoverAndClick(fw *filmWriter, label string, fallback ui.Point, glideFrames, hoverFrames, pressFrames int) ui.Point {
	dst := r.findPoint(label, fallback)
	r.glideTo(fw, dst, glideFrames)
	r.step(fw, hoverFrames)
	r.pressed = true
	r.tt.Press(dst, 0)
	r.step(fw, pressFrames)
	r.pressed = false
	r.ripple = 1.0
	r.tt.Release(dst)
	return dst
}

func (r *liveFilmRig) hoverTarget(fw *filmWriter, label string, fallback ui.Point, glideFrames, hoverFrames int) ui.Point {
	dst := r.findPoint(label, fallback)
	r.glideTo(fw, dst, glideFrames)
	r.step(fw, hoverFrames)
	return dst
}

func generateStage7Films(t *testing.T, dir string) {
	t.Helper()

	t.Run("film-01-page-open", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "01-page-open")
		r.step(fw, 12)
		r.hoverAndClick(fw, "Agents", ui.Point{X: 110, Y: 148}, 16, 12, 6)
		r.step(fw, 20)
		r.hoverTarget(fw, "vector-bake", ui.Point{X: 430, Y: 220}, 14, 10)
		r.hoverAndClick(fw, "Files", ui.Point{X: 110, Y: 214}, 16, 12, 6)
		r.step(fw, 20)
		r.hoverAndClick(fw, "Show panes", ui.Point{X: 380, Y: 24}, 16, 10, 6)
		r.step(fw, 18)
		fw.Close()
	})

	t.Run("film-02-pane-split-move-grow", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.st.Apply(motionState(1, false))
		r.tt.Advance(240 * time.Millisecond)
		fw := startFilm(t, dir, "02-pane-split-move-grow")
		r.step(fw, 12)
		r.hoverAndClick(fw, "Split pane right", ui.Point{X: 1790, Y: 24}, 18, 12, 6)
		r.step(fw, 22)
		div := r.findPoint("Resize the panes", ui.Point{X: 1100, Y: 600})
		r.glideTo(fw, div, 16)
		r.step(fw, 10)
		r.pressed = true
		r.tt.Press(div, 0)
		r.step(fw, 4)
		r.glideTo(fw, ui.Point{X: div.X - 180, Y: div.Y}, 14)
		r.pressed = false
		r.ripple = 1.0
		r.tt.Release(r.cursor)
		r.step(fw, 10)
		r.hoverAndClick(fw, "Make panes equal", ui.Point{X: 1830, Y: 24}, 16, 10, 6)
		r.step(fw, 22)
		r.st.Apply(motionState(1, false))
		r.step(fw, 18)
		fw.Close()
	})

	t.Run("film-03-card-columns", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.mode.Set("agents")
		r.tt.Advance(240 * time.Millisecond)
		fw := startFilm(t, dir, "03-card-columns")
		r.step(fw, 10)
		r.hoverAndClick(fw, "Board", ui.Point{X: 430, Y: 1120}, 16, 12, 6)
		r.step(fw, 16)
		r.hoverTarget(fw, "vector-bake", ui.Point{X: 1120, Y: 240}, 16, 12)
		rows1 := append([]agents.Row(nil), r.ag.Rows.Peek()...)
		rows1[1].Group = appui.GroupNeeds
		rows1[1].State = dc.AgentNeedsInput
		rows1[1].Preview = "Approve vector tile batch for EU?"
		r.ag.Rows.Set(rows1)
		r.ag.NeedsCount.Set(2)
		r.step(fw, 24)
		r.hoverTarget(fw, "vector-bake", ui.Point{X: 560, Y: 360}, 14, 12)
		rows2 := append([]agents.Row(nil), rows1...)
		rows2[1].Group = appui.GroupDone
		rows2[1].State = "done"
		rows2[1].Preview = "Finished zoom 12 vector tiles"
		r.ag.Rows.Set(rows2)
		r.ag.NeedsCount.Set(1)
		r.step(fw, 24)
		fw.Close()
	})

	t.Run("film-04-sheet-open", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "04-sheet-open")
		r.step(fw, 12)
		r.hoverAndClick(fw, "Search", ui.Point{X: 130, Y: 72}, 16, 12, 6)
		r.step(fw, 16)
		r.tt.Type("split")
		r.step(fw, 12)
		r.hoverTarget(fw, "Split right", ui.Point{X: 820, Y: 310}, 14, 12)
		r.pal.Open.Set(false)
		r.step(fw, 10)
		r.asker.Ask(dialog.Ask{
			Title: "Save this layout", Detail: "Store the panes of this session.",
			Action: "Save", Placeholder: "Name",
			RunText: func(string) {},
		})
		r.step(fw, 18)
		r.tt.Type("work")
		r.step(fw, 8)
		r.hoverAndClick(fw, "Save", ui.Point{X: 1120, Y: 660}, 14, 12, 6)
		r.step(fw, 18)
		fw.Close()
	})

	t.Run("film-05-sidebar-fold", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "05-sidebar-fold")
		r.step(fw, 12)
		r.hoverAndClick(fw, "Hide sidebar", ui.Point{X: 280, Y: 24}, 16, 12, 6)
		r.step(fw, 26)
		r.hoverAndClick(fw, "Show sidebar", ui.Point{X: 100, Y: 24}, 14, 12, 6)
		r.step(fw, 24)
		fw.Close()
	})

	t.Run("film-06-answer-sent", func(t *testing.T) {
		r := newLiveFilmRig(t)
		r.mode.Set("agents")
		r.tt.Advance(240 * time.Millisecond)
		fw := startFilm(t, dir, "06-answer-sent")
		r.step(fw, 12)
		r.hoverTarget(fw, "15 minutes", ui.Point{X: 760, Y: 960}, 14, 10)
		r.hoverAndClick(fw, "1 hour", ui.Point{X: 880, Y: 960}, 12, 12, 6)
		r.step(fw, 10)
		r.hoverAndClick(fw, "Send answer", ui.Point{X: 1780, Y: 960}, 16, 12, 6)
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
		fw := startFilm(t, dir, "07-file-saved")
		r.step(fw, 12)
		r.hoverAndClick(fw, "Edit", ui.Point{X: 1680, Y: 72}, 16, 12, 6)
		r.step(fw, 14)
		r.fs.SetEditText("package tiles\n\nimport \"time\"\n\nconst (\n\tmaxEntries = 8192\n\tttlSeconds = 7200\n)\n\nfunc ExpiresAt(now time.Time) time.Time {\n\treturn now.Add(ttlSeconds * time.Second)\n}\n")
		r.step(fw, 12)
		r.hoverAndClick(fw, "Save", ui.Point{X: 1720, Y: 72}, 14, 12, 6)
		stageWaitUntil(t, r.tt, 2*time.Second, "save finished", func() bool {
			return r.fs.Status.Peek() != ""
		})
		r.step(fw, 28)
		fw.Close()
	})

	t.Run("film-08-machine-drop", func(t *testing.T) {
		r := newLiveFilmRig(t)
		fw := startFilm(t, dir, "08-machine-drop")
		r.step(fw, 12)
		r.hoverTarget(fw, "juniper-lab", ui.Point{X: 130, Y: 1090}, 18, 14)
		r.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUnreachable, Reason: "Connection timed out."},
		})
		r.step(fw, 26)
		r.hoverTarget(fw, "This Mac", ui.Point{X: 130, Y: 1050}, 12, 10)
		r.hoverTarget(fw, "juniper-lab", ui.Point{X: 130, Y: 1090}, 12, 8)
		r.hm.Reports.Set([]client.HostReport{
			{Host: "juniper-lab", Status: client.HostUp, DaemonVersion: "v0.14.0", RTTMillis: 2, Sessions: 2},
		})
		r.step(fw, 26)
		fw.Close()
	})
}
