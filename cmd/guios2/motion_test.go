//go:build linux || darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type noopCommander struct{}

func (noopCommander) Go(_ string, _ any, fn func(error)) {
	if fn != nil {
		fn(nil)
	}
}

func motionState(ws int, extraPane bool) *proto.State {
	panes := []proto.Pane{
		{ID: "p1", Title: "Shell", Process: "zsh", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle},
		{ID: "p2", Title: "Tests", Process: "watch", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle},
	}
	tree := &proto.Layout{
		Row:   true,
		Ratio: 0.52,
		A:     &proto.Layout{Pane: "p1"},
		B:     &proto.Layout{Pane: "p2"},
	}
	if ws == 2 {
		panes = []proto.Pane{
			{ID: "p4", Title: "Preview", Process: "vite", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle},
			{ID: "p5", Title: "Inspector", Process: "zsh", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle},
		}
		tree = &proto.Layout{
			Row:   true,
			Ratio: 0.6,
			A:     &proto.Layout{Pane: "p4"},
			B:     &proto.Layout{Pane: "p5"},
		}
	} else if extraPane {
		panes = append(panes, proto.Pane{ID: "p3", Title: "Server", Process: "4040", Shell: "zsh", Dir: "~/rillmap", Status: proto.Idle})
		tree = &proto.Layout{
			Row:   true,
			Ratio: 0.52,
			A:     &proto.Layout{Pane: "p1"},
			B: &proto.Layout{
				Row:   false,
				Ratio: 0.5,
				A:     &proto.Layout{Pane: "p2"},
				B:     &proto.Layout{Pane: "p3"},
			},
		}
	}
	return &proto.State{
		Viewed: "rill",
		Sessions: []proto.Session{
			{
				ID:        "rill",
				Name:      "Rillmap",
				Project:   "rillmap",
				Accent:    "#b8a1f5",
				Workspace: ws,
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Build", Panes: len(panes), Layout: tree},
					{N: 2, Name: "Preview", Panes: 2},
					{N: 3, Name: "Docs", Panes: 1},
				},
				Panes:  panes,
				Pane:   panes[0],
				Layout: tree,
				Focus:  panes[0].ID,
			},
		},
	}
}

type motionRig struct {
	tt  *ui.Tester
	st  *store.Store
	pal *palette.Palette
	ag  *agents.Controller
}

func newMotionRig(t *testing.T, reduceMotion bool) *motionRig {
	t.Helper()
	uiFamily := registerStageFonts(t)
	cfg := config.DefaultConfig()
	st := store.New(noopCommander{})
	st.Conn.Set(store.Conn{Phase: store.Connected})
	st.Apply(motionState(1, false))

	ag := agents.New("This Mac", func(fn func()) { fn() })
	ag.MonoFont = "JetBrainsMono Nerd Font Mono"
	ag.ChangesCount.Set(3)
	ag.Rows.Set([]agents.Row{
		{
			Key:     "\x00Rillmap\x00p2",
			Host:    "",
			Machine: "This Mac",
			Session: "Rillmap",
			Window:  "p2",
			Name:    "Tile cache",
			Harness: "claude",
			Group:   appui.GroupNeeds,
			State:   "needs_you",
			Preview: "When should a tile expire?",
			Item: &dc.AttentionItem{
				ID:      "ask-1",
				Kind:    "ask",
				Summary: "When should a tile expire?",
			},
			Prompt: &dc.Prompt{
				Found:      true,
				Answerable: true,
				Message:    "When should a tile expire?",
				Options: []dc.PromptOption{
					{Label: "15 minutes"},
					{Label: "1 hour"},
					{Label: "1 day"},
				},
			},
		},
	})
	baseClock := time.Date(2026, 6, 15, 14, 32, 0, 0, time.Local)
	ag.SetSeedConversation("\x00Rillmap\x00p2", []appui.Entry{
		{ID: "u1", At: baseClock.Add(-2 * time.Minute).UnixNano(), Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Expire stale tiles on read. Add a test."},
		{ID: "a1", At: baseClock.Add(-30 * time.Second).UnixNano(), Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "I found the lookup in `cache.go`. The tests pass with a one-hour limit."},
	})
	ag.Select("\x00Rillmap\x00p2")
	ag.SelectedOption.Set(1)

	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	pal.OS = "darwin"
	metrics := ui.NewSignalFunc(sidebar.MetricsSample{
		CPUPercent: 12,
		RAMGB:      6.4,
		CPUCurve:   []float32{0.25, 0.30, 0.42, 0.35, 0.28, 0.50, 0.38, 0.65, 0.52, 0.40, 0.58, 0.46},
		RAMCurve:   []float32{0.58, 0.60, 0.62, 0.61, 0.64, 0.63, 0.66, 0.65, 0.68, 0.67, 0.70, 0.69},
	}, nil)
	sb := sidebar.New(st, sidebar.Options{
		Machine:           "This Mac",
		Search:            pal.Show,
		InboxCount:        ag.NeedsCount,
		Agents:            func() { ag.Open.Set(!ag.Open.Peek()) },
		AgentsOpen:        ag.Open,
		ShowWorkspaceMaps: true,
		Metrics:           metrics,
	})
	sh := shell.New(st, shell.Options{
		Sidebar:           sb.View,
		Workspaces:        func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
		ModeActive:        ag.Open.Get,
		ModeTopBar:        func() { ag.TopBar(st) },
		ModeView:          ag.View,
		StageActions:      true,
		ShowTrafficLights: true,
	})
	_ = actions.NewHandlers(reg, actions.Deps{
		Store:   st,
		Sidebar: sh.SidebarShown,
		Palette: pal.Show,
	})
	tt := ui.NewTesterWith(func() {
		ui.Current().Root().Style(s.Font(uiFamily))
		sh.View()
		pal.View()
	}, 1440, 900, ui.TesterOptions{
		Dark:         true,
		ReduceMotion: reduceMotion,
		Now:          time.Unix(1700000000, 0),
	})
	t.Cleanup(tt.Close)
	tt.Frame()
	return &motionRig{tt: tt, st: st, pal: pal, ag: ag}
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func rgbaEqual(a, b *image.RGBA) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	return bytes.Equal(a.Pix, b.Pix)
}

func downscaleHalf(src *image.RGBA) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := sw/3, sh/3
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var r, g, b, a uint32
			for sy := range 3 {
				for sx := range 3 {
					o := src.PixOffset(x*3+sx, y*3+sy)
					r += uint32(src.Pix[o])
					g += uint32(src.Pix[o+1])
					b += uint32(src.Pix[o+2])
					a += uint32(src.Pix[o+3])
				}
			}
			o := dst.PixOffset(x, y)
			dst.Pix[o] = uint8(r / 9)
			dst.Pix[o+1] = uint8(g / 9)
			dst.Pix[o+2] = uint8(b / 9)
			dst.Pix[o+3] = uint8(a / 9)
		}
	}
	return dst
}

func saveMotionStrip(t *testing.T, dir, name string, frames []*image.RGBA) {
	t.Helper()
	if dir == "" || len(frames) == 0 {
		return
	}
	thumbs := make([]*image.RGBA, len(frames))
	for i, f := range frames {
		thumbs[i] = downscaleHalf(f)
	}
	tw, th := thumbs[0].Bounds().Dx(), thumbs[0].Bounds().Dy()
	const pad, gap = 16, 12
	w := pad*2 + len(thumbs)*tw + (len(thumbs)-1)*gap
	h := pad*2 + th
	strip := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(strip, strip.Bounds(), &image.Uniform{color.RGBA{0x12, 0x11, 0x1b, 0xff}}, image.Point{}, draw.Src)
	borderCol := color.RGBA{0x44, 0x41, 0x5c, 0xff}
	for i, thm := range thumbs {
		x0 := pad + i*(tw+gap)
		y0 := pad
		rect := image.Rect(x0, y0, x0+tw, y0+th)
		draw.Draw(strip, rect, thm, image.Point{}, draw.Src)
		for x := x0 - 1; x <= x0+tw; x++ {
			strip.SetRGBA(x, y0-1, borderCol)
			strip.SetRGBA(x, y0+th, borderCol)
		}
		for y := y0 - 1; y <= y0+th; y++ {
			strip.SetRGBA(x0-1, y, borderCol)
			strip.SetRGBA(x0+tw, y, borderCol)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, strip); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func captureStrip(t *testing.T, tt *ui.Tester, steps []time.Duration) []*image.RGBA {
	t.Helper()
	out := make([]*image.RGBA, 0, len(steps)+1)
	tt.Frame()
	out = append(out, cloneRGBA(tt.Image()))
	for _, d := range steps {
		tt.Advance(d)
		out = append(out, cloneRGBA(tt.Image()))
	}
	return out
}

func changedArea(a, b *image.RGBA) image.Rectangle {
	var area image.Rectangle
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		for x := a.Rect.Min.X; x < a.Rect.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				area = area.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return area
}

func TestMotionTransitionsAndReduceMotion(t *testing.T) {
	outDir := os.Getenv("GUIOS2_STAGE1_OUT")

	t.Run("palette", func(t *testing.T) {
		r := newMotionRig(t, false)
		r.pal.ShowWith("split")
		frames := captureStrip(t, r.tt, []time.Duration{45 * time.Millisecond, 55 * time.Millisecond, 120 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("palette open did not animate across frames")
		}
		if rgbaEqual(frames[1], frames[len(frames)-1]) {
			t.Fatal("palette mid-frame already equals settled frame")
		}
		saveMotionStrip(t, outDir, "motion-palette.png", frames)

		red := newMotionRig(t, true)
		red.pal.ShowWith("split")
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("palette animated while ReduceMotion is set")
		}
		f0 := cloneRGBA(red.tt.Image())
		red.tt.Advance(220 * time.Millisecond)
		if !rgbaEqual(f0, red.tt.Image()) {
			t.Fatal("palette frame changed after 0 ms under ReduceMotion")
		}
	})

	t.Run("workspace", func(t *testing.T) {
		r := newMotionRig(t, false)
		r.st.Apply(motionState(2, false))
		frames := captureStrip(t, r.tt, []time.Duration{45 * time.Millisecond, 55 * time.Millisecond, 120 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("workspace switch did not animate across frames")
		}
		if rgbaEqual(frames[1], frames[len(frames)-1]) {
			t.Fatal("workspace switch mid-frame already equals settled frame")
		}
		saveMotionStrip(t, outDir, "motion-workspace.png", frames)

		red := newMotionRig(t, true)
		red.st.Apply(motionState(2, false))
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("workspace switch animated while ReduceMotion is set")
		}
		f0 := cloneRGBA(red.tt.Image())
		red.tt.Advance(220 * time.Millisecond)
		if !rgbaEqual(f0, red.tt.Image()) {
			t.Fatalf("workspace switch changed after 0 ms under ReduceMotion, in %v", changedArea(f0, red.tt.Image()))
		}
	})

	t.Run("agents", func(t *testing.T) {
		r := newMotionRig(t, false)
		r.ag.Open.Set(true)
		frames := captureStrip(t, r.tt, []time.Duration{50 * time.Millisecond, 60 * time.Millisecond, 130 * time.Millisecond})
		if rgbaEqual(frames[0], frames[len(frames)-1]) {
			t.Fatal("agents open did not animate across frames")
		}
		if rgbaEqual(frames[1], frames[len(frames)-1]) {
			t.Fatal("agents mid-frame already equals settled frame")
		}
		saveMotionStrip(t, outDir, "motion-agents.png", frames)

		red := newMotionRig(t, true)
		red.ag.Open.Set(true)
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("agents open animated while ReduceMotion is set")
		}
		f0 := cloneRGBA(red.tt.Image())
		red.tt.Advance(220 * time.Millisecond)
		if !rgbaEqual(f0, red.tt.Image()) {
			t.Fatal("agents open changed after 0 ms under ReduceMotion")
		}
	})

	t.Run("pane-open-close", func(t *testing.T) {
		r := newMotionRig(t, false)
		r.st.Apply(motionState(1, true))
		openFrames := captureStrip(t, r.tt, []time.Duration{55 * time.Millisecond, 140 * time.Millisecond})
		if rgbaEqual(openFrames[0], openFrames[len(openFrames)-1]) {
			t.Fatal("pane open did not animate across frames")
		}
		r.st.Apply(motionState(1, false))
		closeFrames := captureStrip(t, r.tt, []time.Duration{50 * time.Millisecond, 130 * time.Millisecond})
		if rgbaEqual(closeFrames[0], closeFrames[len(closeFrames)-1]) {
			t.Fatal("pane close did not animate across frames")
		}
		saveMotionStrip(t, outDir, "motion-pane.png", append(openFrames, closeFrames...))

		red := newMotionRig(t, true)
		red.st.Apply(motionState(1, true))
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("pane open animated while ReduceMotion is set")
		}
		red.st.Apply(motionState(1, false))
		red.tt.Frame()
		if red.tt.Animating() {
			t.Fatal("pane close animated while ReduceMotion is set")
		}
	})
}
