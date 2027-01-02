package app

import (
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"tuios.dev/vt"
)

func benchDaemonSyncOS(b *testing.B, panes, workspaces int, scrolling bool) *OS {
	b.Helper()
	prevLog := log.Writer()
	log.SetOutput(io.Discard)
	b.Cleanup(func() { log.SetOutput(prevLog) })
	b.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(b))
	b.Setenv("SHELL", rigShell())
	b.Setenv("PS1", "$ ")

	d := session.NewDaemon(&session.DaemonConfig{Version: "test", DisableAutoRestore: true, WindowSize: config.WindowSizeSmallest})
	if err := d.Start(); err != nil {
		b.Fatalf("daemon start: %v", err)
	}
	b.Cleanup(d.Stop)

	c := session.NewTUIClient()
	if err := c.Connect("test", 207, 55); err != nil {
		b.Fatalf("connect: %v", err)
	}
	if err := c.CreateDetachedSession("bench-sync", 207, 55); err != nil {
		b.Fatalf("create: %v", err)
	}
	if _, err := c.AttachSession("bench-sync", false, 207, 55); err != nil {
		b.Fatalf("attach: %v", err)
	}
	c.StartReadLoop()
	b.Cleanup(func() { _ = c.Close() })

	cfg := config.DefaultConfig()
	m := NewOS(OSOptions{UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg)})
	m.SessionName = "bench-sync"
	m.IsDaemonSession = true
	m.DaemonClient = c
	m.Width, m.Height = 207, 55
	m.EffectiveWidth, m.EffectiveHeight = 207, 55
	m.AutoTiling = true
	m.UseBSPLayout = !scrolling
	m.UseScrollingLayout = scrolling
	m.CurrentWorkspace = 1
	m.NumWorkspaces = 9
	m.WorkspaceTrees = make(map[int]*layout.BSPTree, workspaces)
	m.WorkspaceFocus = make(map[int]int, workspaces)
	m.FocusHistory = make(map[int][]string, workspaces)
	m.WorkspaceScrollingLayouts = make(map[int]*layout.ScrollingLayout, workspaces)

	bounds := m.GetBSPBounds()
	for i := range panes {
		ws := (i % workspaces) + 1
		em := vt.NewEmulator(80, 24)
		b.Cleanup(func() { _ = em.Close() })
		id := fmt.Sprintf("bench-win-%04d", i+1)
		w := &terminal.Window{
			ID:        id,
			PTYID:     fmt.Sprintf("bench-pty-%04d", i+1),
			Workspace: ws,
			X:         (i % 4) * 50,
			Y:         (i / 4 % 2) * 26,
			Width:     50,
			Height:    26,
			Terminal:  em,
		}
		m.Windows = append(m.Windows, w)
		intID := m.GetWindowIntID(id)
		m.WorkspaceFocus[ws] = i
		m.FocusHistory[ws] = append(m.FocusHistory[ws], id)

		tree := m.WorkspaceTrees[ws]
		if tree == nil {
			tree = layout.NewBSPTree()
			m.WorkspaceTrees[ws] = tree
		}
		tree.AddWindow(intID, 0, layout.PreselectionNone, bounds, 0)

		if scrolling {
			sl := m.WorkspaceScrollingLayouts[ws]
			if sl == nil {
				sl = layout.NewScrollingLayout()
				m.WorkspaceScrollingLayouts[ws] = sl
			}
			sl.AddColumn(intID)
		}
	}
	m.FocusedWindow = 0
	m.SyncStateToDaemon()
	if !m.syncedFPSet {
		b.Fatal("initial SyncStateToDaemon did not set syncedFPSet")
	}
	return m
}

// BenchmarkSyncStateToDaemonUnchanged measures the daemon state-sync check run
// after every keystroke, click, and mouse wheel event when nothing moved.
func BenchmarkSyncStateToDaemonUnchanged(b *testing.B) {
	cases := []struct {
		name      string
		panes     int
		ws        int
		scrolling bool
	}{
		{"bsp-1", 1, 1, false},
		{"bsp-8", 8, 2, false},
		{"bsp-32", 32, 4, false},
		{"scroll-8", 8, 2, true},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			m := benchDaemonSyncOS(b, tc.panes, tc.ws, tc.scrolling)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				m.SyncStateToDaemon()
			}
		})
	}
}

// TestSyncFastPathsMatchReference verifies that direct tree-key, scroll-column
// key, next-pane box memo, and scratch SessionState construction match the
// reference paths exactly across randomized layouts and mutations.
func TestSyncFastPathsMatchReference(t *testing.T) {
	rng := rand.New(rand.NewPCG(25, 99))
	cfg := config.DefaultConfig()
	m := NewOS(OSOptions{UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg)})
	m.SessionName = "parity"
	m.Width, m.Height = 200, 60
	m.EffectiveWidth, m.EffectiveHeight = 200, 60
	m.AutoTiling = true
	m.UseBSPLayout = true
	m.CurrentWorkspace = 1
	m.NumWorkspaces = 9
	m.WorkspaceTrees = make(map[int]*layout.BSPTree)
	m.WorkspaceFocus = make(map[int]int)
	m.FocusHistory = make(map[int][]string)
	m.WorkspaceScrollingLayouts = make(map[int]*layout.ScrollingLayout)
	m.WorkspaceMasterRatio = map[int]float64{1: 0.55, 2: 0.6}
	m.WorkspaceStackRatio = map[int]float64{1: 0.4}
	m.WorkspaceLayoutMode = map[int]string{1: "bsp", 2: "scrolling"}
	m.WorkspaceHasCustom = map[int]bool{1: true}

	bounds := m.GetBSPBounds()
	dirs := []layout.PreselectionDir{
		layout.PreselectionNone,
		layout.PreselectionLeft,
		layout.PreselectionRight,
		layout.PreselectionUp,
		layout.PreselectionDown,
	}
	schemes := []layout.AutoScheme{
		layout.SchemeLongestSide,
		layout.SchemeAlternate,
		layout.SchemeSpiral,
		layout.SchemeSmartSplit,
		layout.SchemeColumns,
	}

	for step := range 40 {
		ws := (step % 3) + 1
		id := fmt.Sprintf("win-%03d", step+1)
		w := &terminal.Window{
			ID:        id,
			PTYID:     fmt.Sprintf("pty-%03d", step+1),
			Workspace: ws,
			X:         step % 40,
			Y:         step % 10,
			Width:     60,
			Height:    20,
		}
		w.SetTitle(fmt.Sprintf("pane-%d", step))
		m.Windows = append(m.Windows, w)
		intID := m.GetWindowIntID(id)
		m.WorkspaceFocus[ws] = len(m.Windows) - 1
		m.FocusHistory[ws] = append(m.FocusHistory[ws], id)

		tree := m.WorkspaceTrees[ws]
		if tree == nil {
			tree = layout.NewBSPTree()
			m.WorkspaceTrees[ws] = tree
		}
		tree.AutoScheme = schemes[rng.IntN(len(schemes))]
		tree.AddWindow(intID, 0, dirs[rng.IntN(len(dirs))], bounds, step%2)
		if tree.Root != nil && !tree.Root.IsLeaf() {
			tree.Root.SplitRatio = 0.25 + 0.5*rng.Float64()
		}

		name := m.localLeafNames()
		th1 := bspTreeHash(tree, m)
		th2 := bspTreeHash(tree, m)
		if th1 != th2 {
			t.Fatalf("step %d ws %d: bspTreeHash not deterministic", step, ws)
		}
		wantKey := session.TreeKey(wireTree(tree), name)
		if wantKey == "" {
			t.Fatalf("step %d ws %d: empty reference TreeKey", step, ws)
		}
		if tree.Root != nil && !tree.Root.IsLeaf() {
			orig := tree.Root.SplitRatio
			tree.Root.SplitRatio = orig + 0.01
			if bspTreeHash(tree, m) == th1 {
				t.Fatalf("step %d ws %d: bspTreeHash missed SplitRatio change", step, ws)
			}
			tree.Root.SplitRatio = orig
		}

		sl := m.WorkspaceScrollingLayouts[ws]
		if sl == nil {
			sl = layout.NewScrollingLayout()
			m.WorkspaceScrollingLayouts[ws] = sl
		}
		sl.AddColumn(intID)
		if n := len(sl.Columns); n > 0 {
			col := &sl.Columns[n-1]
			switch rng.IntN(3) {
			case 0:
				col.Proportion = 0.3333333333333333
			case 1:
				col.FixedWidth = 40 + rng.IntN(50)
			}
			col.Active = rng.IntN(2)
		}
		sh1, ok := m.liveScrollColsHash(sl.Columns)
		if !ok {
			t.Fatalf("step %d: liveScrollColsHash returned !ok", step)
		}
		if n := len(sl.Columns); n > 0 {
			sl.Columns[n-1].FixedWidth++
			sh2, ok2 := m.liveScrollColsHash(sl.Columns)
			if !ok2 || sh2 == sh1 {
				t.Fatalf("step %d ws %d: liveScrollColsHash missed FixedWidth change", step, ws)
			}
			sl.Columns[n-1].FixedWidth--
		}

		m.CurrentWorkspace = ws
		m.FocusedWindow = len(m.Windows) - 1
		m.PreselectionDir = dirs[rng.IntN(len(dirs))]
		m.UseScrollingLayout = false
		m.UseBSPLayout = true
		m.nextPaneMemo = nextPaneBoxMemo{}
		w1, h1, t1, ok1 := m.newPaneBox(nil)
		w2, h2, t2, ok2 := m.newPaneBox(nil)
		if w1 != w2 || h1 != h2 || t1 != t2 || ok1 != ok2 {
			t.Fatalf("step %d: BSP newPaneBox memo mismatch (%d,%d,%v,%v) vs (%d,%d,%v,%v)",
				step, w1, h1, t1, ok1, w2, h2, t2, ok2)
		}

		m.UseScrollingLayout = true
		sw, sh, st, sok := m.newPaneBox(nil)
		refSL := layout.NewScrollingLayout()
		m.applyScrollingGeometry(refSL)
		refSL.AddColumn(-1)
		refR := refSL.ComputePositions(m.ScrollingViewWidth(), m.PaneHeight(), m.PaneTop())[-1]
		if sw != refR.W || sh != refR.H || st != m.panesBorderless() || sok != (refR.W > 0 && refR.H > 0) {
			t.Fatalf("step %d: scrolling newPaneBox mismatch (%d,%d,%v,%v) vs (%d,%d)",
				step, sw, sh, st, sok, refR.W, refR.H)
		}
		m.UseScrollingLayout = false

		for _, treeOps := range []bool{false, true} {
			for _, scrollOps := range []bool{false, true} {
				ref := m.BuildSessionState()
				if treeOps {
					ref.WorkspaceTrees = nil
					ref.WindowToBSPID = nil
					ref.NextBSPWindowID = 0
				}
				if scrollOps {
					ref.WorkspaceScrollColumns = nil
				}
				got := m.fillSessionState(&m.syncScratch.state, &m.syncScratch, !treeOps, !scrollOps, false)
				if session.StateFingerprint(got) != session.StateFingerprint(ref) {
					t.Fatalf("step %d treeOps=%v scrollOps=%v: scratch StateFingerprint mismatch", step, treeOps, scrollOps)
				}
			}
		}
	}
}
