//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func gridLayout(ids []string, cols int) *proto.Layout {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) == 1 {
		return &proto.Layout{Pane: ids[0]}
	}
	rows := (len(ids) + cols - 1) / cols
	var makeRow func(rowIDs []string) *proto.Layout
	makeRow = func(rowIDs []string) *proto.Layout {
		if len(rowIDs) == 1 {
			return &proto.Layout{Pane: rowIDs[0]}
		}
		return &proto.Layout{
			Row:   true,
			Ratio: 1.0 / float64(len(rowIDs)),
			A:     &proto.Layout{Pane: rowIDs[0]},
			B:     makeRow(rowIDs[1:]),
		}
	}
	var makeGrid func(r int) *proto.Layout
	makeGrid = func(r int) *proto.Layout {
		start := r * cols
		end := min(start+cols, len(ids))
		cur := makeRow(ids[start:end])
		if r == rows-1 {
			return cur
		}
		rem := rows - r
		return &proto.Layout{
			Row:   false,
			Ratio: 1.0 / float64(rem),
			A:     cur,
			B:     makeGrid(r + 1),
		}
	}
	return makeGrid(0)
}

func makeNPanesState(n, cols int) (*proto.State, []string) {
	ids := make([]string, n)
	panes := make([]proto.Pane, n)
	for i := range n {
		id := fmt.Sprintf("p%d", i+1)
		ids[i] = id
		panes[i] = proto.Pane{
			ID:      id,
			Title:   fmt.Sprintf("pane-%d", i+1),
			Process: "zsh",
			Shell:   "zsh",
			Dir:     "/src/rillmap",
			Status:  proto.Idle,
		}
	}
	lay := gridLayout(ids, cols)
	lay2 := &proto.Layout{Row: true, Ratio: 0.5, A: &proto.Layout{Pane: "w2p1"}, B: &proto.Layout{Pane: "w2p2"}}
	return &proto.State{
		Viewed: "s0",
		Sessions: []proto.Session{
			{
				ID: "s0", Name: "Rillmap", Project: "rillmap", Workspace: 1, Focus: ids[0],
				Workspaces: []proto.Workspace{
					{N: 1, Name: "Code", Panes: n, PaneIDs: ids, Focus: ids[0], Layout: lay},
					{N: 2, Name: "Logs", Panes: 2, PaneIDs: []string{"w2p1", "w2p2"}, Focus: "w2p1", Layout: lay2},
				},
				Panes:  panes,
				Pane:   panes[0],
				Layout: lay,
			},
			{
				ID: "s1", Name: "Juniper", Project: "juniper", Workspace: 1, Focus: "s1p1",
				Workspaces: []proto.Workspace{{N: 1, Name: "Main", Panes: 1, PaneIDs: []string{"s1p1"}, Focus: "s1p1", Layout: &proto.Layout{Pane: "s1p1"}}},
				Panes:      []proto.Pane{{ID: "s1p1", Title: "eval", Process: "claude", Agent: "claude", Dir: "/src/juniper", Status: proto.Working}},
				Pane:       proto.Pane{ID: "s1p1", Title: "eval", Process: "claude", Agent: "claude", Dir: "/src/juniper", Status: proto.Working},
				Layout:     &proto.Layout{Pane: "s1p1"},
			},
		},
	}, ids
}

func TestRound6Point1DamageProbe(t *testing.T) {
	if os.Getenv("MYGO_DAMAGE_PROBE") != "1" {
		t.Skip("set MYGO_DAMAGE_PROBE=1 to run damage probe")
	}
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	runScenario := func(name string, nPanes, cols int, scale float32) {
		fmt.Printf("\n=== SCENARIO %s (panes=%d, scale=%.0fx) ===\n", name, nPanes, scale)
		pipes := map[string]*echoPipe{}
		terms := map[string]*terminal.Terminal{}
		set := settings.Default()
		lt, dt := term.Themes("", "")

		a := newApp(appOptions{
			Prefs:     testPrefs(),
			Config:    config.DefaultConfig(),
			LocalName: "This Mac",
			Quit:      func() {},
		})
		a.st.Conn.Set(store.Conn{Phase: store.Connected})
		st0, ids := makeNPanesState(nPanes, cols)
		a.st.Apply(st0)

		slot.Register(slot.Terminal, func(p slot.Pane) {
			ep := newEchoPipe()
			pipes[p.ID] = ep
			tm, err := terminal.New(terminal.Options{
				Font:      term.Font(set),
				Theme:     lt,
				DarkTheme: dt,
				Conn:      ep,
			})
			if err != nil {
				t.Fatalf("terminal.New(%s): %v", p.ID, err)
			}
			terms[p.ID] = tm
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
		}, 1440, 900, ui.TesterOptions{Dark: true})
		defer func() {
			tt.Close()
			a.Detach()
		}()
		if scale > 1 {
			tt.SetScale(scale)
		}
		for range 5 {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}
		for _, id := range ids {
			if ep := pipes[id]; ep != nil {
				_, _ = fmt.Fprintf(ep.in, "user@host:~/src/rillmap$ ls -la\r\ntotal 48\r\ndrwxr-xr-x 8 user staff 256 cache.go router.go\r\nuser@host:~/src/rillmap$ ")
			}
		}
		for range 4 {
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}

		mark := func(label string, fn func()) {
			before := tt.Stats()
			fmt.Printf("--- %s ---\n", label)
			fn()
			after := tt.Stats()
			fmt.Printf("STATS %s: frames=%d painted=%d reused=%d moved=%d layers=%d measured=%d arranged=%d shaped=%d\n",
				label,
				after.Frames-before.Frames,
				after.Painted-before.Painted,
				after.Reused-before.Reused,
				after.Moved-before.Moved,
				after.Layers-before.Layers,
				after.Measured-before.Measured,
				after.Arranged-before.Arranged,
				after.Shaped-before.Shaped,
			)
		}

		mark("idle-noop", func() {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		})

		mark("type-1-char-p1", func() {
			for _, ch := range []string{"a", "b", "c", "d"} {
				_, _ = pipes[ids[0]].in.Write([]byte(ch))
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		})

		mark("cursor-blink-600ms", func() {
			tt.Advance(610 * time.Millisecond)
			tt.Frame()
			tt.Advance(610 * time.Millisecond)
			tt.Frame()
		})

		mark("1-pane-line-output", func() {
			for i := range 3 {
				_, _ = fmt.Fprintf(pipes[ids[0]].in, "\r\nbuild step %d: compiled pkg/tiles in 14ms", i)
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		})

		mark("all-panes-1-line-each", func() {
			for step := range 3 {
				for idx, id := range ids {
					if ep := pipes[id]; ep != nil {
						_, _ = fmt.Fprintf(ep.in, "\r\n[%d] pane %d tick", step, idx+1)
					}
				}
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
		})

		if nPanes == 6 {
			mark("sidebar-hover", func() {
				if r, ok := tt.Find("Juniper"); ok {
					tt.MoveTo(ui.Point{X: r.X + 20, Y: r.Y + r.H/2})
					tt.Advance(16 * time.Millisecond)
					tt.Frame()
					tt.Advance(120 * time.Millisecond)
					tt.Frame()
				}
			})

			mark("mode-open-agents-animate", func() {
				a.openMode("agents")
				for range 4 {
					tt.Advance(40 * time.Millisecond)
					tt.Frame()
				}
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
			})

			mark("mode-close-agents", func() {
				a.openMode("")
				for range 4 {
					tt.Advance(40 * time.Millisecond)
					tt.Frame()
				}
				tt.Advance(200 * time.Millisecond)
				tt.Frame()
			})

			mark("palette-open-type-close", func() {
				a.ch.palette.Show()
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
				tt.Advance(180 * time.Millisecond)
				tt.Frame()
				tt.Type("sp")
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
				tt.Key(0, ui.KeyEscape)
				tt.Advance(180 * time.Millisecond)
				tt.Frame()
			})

			mark("theme-toggle-light-dark", func() {
				cur := a.pr.Settings.Peek()
				cur.Appearance = "light"
				a.pr.Settings.Set(cur)
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
				cur.Appearance = "dark"
				a.pr.Settings.Set(cur)
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			})

			mark("window-resize-step", func() {
				tt.Resize(1450, 900)
				tt.Frame()
				tt.Resize(1460, 900)
				tt.Frame()
			})
		}
	}

	runScenario("6-panes-2x", 6, 3, 2)
	runScenario("12-panes-2x", 12, 4, 2)
}
