//go:build linux || darwin

package main

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func medianMs(durs []time.Duration) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	return float64(cp[len(cp)/2].Microseconds()) / 1000.0
}

func p95Ms(durs []time.Duration) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := (len(cp)*95 + 99) / 100
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Microseconds()) / 1000.0
}

func TestStage6PartCLoad60SessionsSidebar(t *testing.T) {
	slot.Register(slot.Terminal, nil)
	slot.Register(slot.Browser, nil)
	st := store.New(nil)
	st.Conn.Set(store.Conn{Phase: store.Connected})

	sessions := make([]proto.Session, 60)
	for i := range 60 {
		sid := fmt.Sprintf("sess-%02d", i+1)
		p1 := proto.Pane{ID: fmt.Sprintf("p-%02d-a", i+1), Title: "shell", Process: "zsh", Shell: "zsh", Dir: "/src/proj", Status: proto.Idle}
		p2 := proto.Pane{ID: fmt.Sprintf("p-%02d-b", i+1), Title: fmt.Sprintf("agent-%02d", i+1), Process: "claude", Agent: "claude", Dir: "/src/proj", Status: proto.Working}
		lay := &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: p1.ID}, B: &proto.Layout{Pane: p2.ID}}
		sessions[i] = proto.Session{
			ID: sid, Name: fmt.Sprintf("project-%02d", i+1), Project: "work", Workspace: 1, Focus: p1.ID,
			Workspaces: []proto.Workspace{{N: 1, Name: "Main", Panes: 2, PaneIDs: []string{p1.ID, p2.ID}, Focus: p1.ID, Layout: lay}},
			Panes:      []proto.Pane{p1, p2},
			Pane:       p1,
			Layout:     lay,
		}
	}
	st.Apply(&proto.State{Viewed: "sess-01", Sessions: sessions})

	cfg := config.DefaultConfig()
	reg := actions.NewRegistry()
	pal := palette.New(st, reg, func() *config.UserConfig { return cfg })
	ag := agents.New("This Mac", func(fn func()) { fn() })
	t.Cleanup(ag.Close)
	sb := sidebar.New(st, sidebar.Options{
		Machine: "This Mac", Search: pal.Show, InboxCount: ag.NeedsCount,
		Agents: func() { ag.Open.Set(!ag.Open.Peek()) }, AgentsOpen: ag.Open,
		ShowWorkspaceMaps: true,
	})
	sh := shell.New(st, shell.Options{
		Sidebar: sb.View, Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{}) },
		ModeActive: ag.Open.Get, ModeTopBar: func() { ag.TopBar(st) }, ModeView: ag.View, StageActions: true,
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		sh.View()
		pal.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	for range 3 {
		tt.Frame()
	}

	const frames = 25
	durs := make([]time.Duration, 0, frames)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range frames {
		t0 := time.Now()
		st.Select(fmt.Sprintf("sess-%02d", (i%60)+1))
		tt.Frame()
		durs = append(durs, time.Since(t0))
	}
	runtime.ReadMemStats(&after)
	kb := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / frames
	t.Logf("partc_60_sessions: median=%.2f ms/frame, p95=%.2f ms/frame, %.1f KB/frame", medianMs(durs), p95Ms(durs), kb)
}

func TestStage6PartCLoad200AgentsBoard(t *testing.T) {
	ag := agents.New("This Mac", func(fn func()) { fn() })
	t.Cleanup(ag.Close)
	rows := make([]agents.Row, 200)
	now := time.Now().Unix()
	for i := range 200 {
		grp := appui.GroupWorking
		st := dc.AgentWorking
		switch {
		case i < 40:
			grp = appui.GroupNeeds
			st = dc.AgentNeedsInput
		case i >= 150:
			grp = appui.GroupDone
			st = "done"
		}
		host, mach := "", "This Mac"
		if i%2 == 1 {
			host, mach = "juniper-lab", "juniper-lab"
		}
		rows[i] = agents.Row{
			Key:     fmt.Sprintf("%s/s%02d/w%03d", host, i%20, i),
			Host:    host,
			Machine: mach,
			Session: fmt.Sprintf("session-%02d", i%20),
			Window:  fmt.Sprintf("w%03d", i),
			Name:    fmt.Sprintf("worker-%03d", i),
			Harness: "claude",
			Group:   grp,
			State:   st,
			StateAt: now - int64(i),
			Preview: fmt.Sprintf("Processing batch shard %d of 200", i+1),
		}
	}
	ag.Rows.Set(rows)
	ag.NeedsCount.Set(40)
	ag.Open.Set(true)
	ag.ViewMode.Set("board")

	tMount := time.Now()
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ag.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()
	mountMs := float64(time.Since(tMount).Microseconds()) / 1000.0

	const frames = 20
	durs := make([]time.Duration, 0, frames)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range frames {
		t0 := time.Now()
		updated := make([]agents.Row, len(rows))
		copy(updated, rows)
		updated[i%len(updated)].Preview = fmt.Sprintf("Tick %d shard progress", i)
		ag.Rows.Set(updated)
		tt.Frame()
		durs = append(durs, time.Since(t0))
	}
	runtime.ReadMemStats(&after)
	kb := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / frames
	t.Logf("partc_200_agents_board: mount=%.2f ms, median=%.2f ms/frame, p95=%.2f ms/frame, %.1f KB/frame",
		mountMs, medianMs(durs), p95Ms(durs), kb)
}

func TestStage6PartCLoad5000EntryConversation(t *testing.T) {
	ag := agents.New("This Mac", func(fn func()) { fn() })
	t.Cleanup(ag.Close)
	key := "/rillmap/w1"
	ag.Rows.Set([]agents.Row{{
		Key: key, Machine: "This Mac", Session: "rillmap", Window: "w1",
		Name: "tile-cache", Harness: "claude", Group: appui.GroupWorking,
		State: dc.AgentWorking, StateAt: time.Now().Unix(), Preview: "Long transcript",
	}})
	entries := make([]appui.Entry, 5000)
	for i := range 5000 {
		switch i % 3 {
		case 0:
			entries[i] = appui.Entry{Kind: "user", Text: fmt.Sprintf("Check shard %d cache invalidation rule.", i)}
		case 1:
			entries[i] = appui.Entry{Kind: "assistant", Text: fmt.Sprintf("Verified shard %d TTL and eviction path in `cache.go`.", i)}
		default:
			entries[i] = appui.Entry{Kind: "tool_use", Tool: "read_file", Target: fmt.Sprintf("tiles/shard_%04d.go", i)}
		}
	}
	ag.SetSeedConversation(key, entries)
	ag.Select(key)
	ag.Open.Set(true)
	ag.ViewMode.Set("list")

	tMount := time.Now()
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ag.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()
	mountMs := float64(time.Since(tMount).Microseconds()) / 1000.0

	const frames = 20
	durs := make([]time.Duration, 0, frames)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range frames {
		t0 := time.Now()
		ag.ReplyText.Set(fmt.Sprintf("Reply draft keystroke %d", i))
		tt.Frame()
		durs = append(durs, time.Since(t0))
	}
	runtime.ReadMemStats(&after)
	kb := float64(after.TotalAlloc-before.TotalAlloc) / 1024.0 / frames
	t.Logf("partc_5000_conv: mount=%.2f ms, median=%.2f ms/frame, p95=%.2f ms/frame, %.1f KB/frame",
		mountMs, medianMs(durs), p95Ms(durs), kb)
}

func TestStage6PartCLoad30Panes4FloodingTypingAndMemory(t *testing.T) {
	set := settings.Default()
	l, d := term.Themes("", "")
	const totalPanes = 30
	const floodPanes = 4

	pipes := make([]*echoPipe, totalPanes)
	terms := make([]*terminal.Terminal, totalPanes)
	for i := range totalPanes {
		p := newEchoPipe()
		pipes[i] = p
		t.Cleanup(func() { _ = p.Close() })
		tm, err := terminal.New(terminal.Options{
			Font:       term.Font(set),
			Theme:      l,
			DarkTheme:  d,
			Conn:       p,
			Scrollback: 1 << 20,
		})
		if err != nil {
			t.Fatalf("terminal.New %d: %v", i, err)
		}
		tm.Resize(80, 24)
		terms[i] = tm
		t.Cleanup(func() { _ = tm.Close() })
	}

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Base), s.Gap(4)).Children(func() {
			for row := range 5 {
				r := row
				ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(4)).Children(func() {
					for col := range 6 {
						idx := r*6 + col
						terminal.View(terms[idx]).Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.MinWidth(0))
					}
				})
			}
		})
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	stopFlood := make(chan struct{})
	floodLine := []byte("14:32:01 INFO flood-worker GET /tiles/12/4096/8.png 200 2ms cache=hit\r\n")
	for f := range floodPanes {
		p := pipes[f]
		go func() {
			tk := time.NewTicker(2 * time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-stopFlood:
					return
				case <-tk.C:
					_, _ = p.in.Write(floodLine)
				}
			}
		}()
	}
	defer close(stopFlood)

	for range 5 {
		tt.Frame()
	}

	const keystrokes = 30
	typeDurs := make([]time.Duration, 0, keystrokes)
	for i := range keystrokes {
		ch := []byte{byte('a' + (i % 26))}
		t0 := time.Now()
		_, _ = pipes[floodPanes].in.Write(ch)
		tt.Frame()
		typeDurs = append(typeDurs, time.Since(t0))
	}

	var batch strings.Builder
	for i := range 20 {
		fmt.Fprintf(&batch, "steady-state tick line %d ok\r\n", i)
	}
	batchBytes := []byte(batch.String())

	runtime.GC()
	var mMid, mEnd runtime.MemStats
	for tick := range 200 {
		for f := range floodPanes {
			_, _ = pipes[f].in.Write(batchBytes)
		}
		if tick%4 == 0 {
			tt.Frame()
		}
		if tick == 49 {
			runtime.GC()
			runtime.ReadMemStats(&mMid)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&mEnd)

	midMB := float64(mMid.HeapAlloc) / (1 << 20)
	endMB := float64(mEnd.HeapAlloc) / (1 << 20)
	deltaMB := endMB - midMB
	t.Logf("partc_30_panes_4_flood: typing median=%.2f ms/key, p95=%.2f ms/key; steady_heap mid=%.2f MiB end=%.2f MiB delta=%+.2f MiB",
		medianMs(typeDurs), p95Ms(typeDurs), midMB, endMB, deltaMB)
}
