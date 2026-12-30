package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func submenuFixture(t *testing.T, width, x int) *OS {
	t.Helper()
	m := ctxMenuOS(t, width, 36)
	m.UserConfig.Menus = map[string]config.MenuSpec{
		"tools": {Title: "Tools", Items: []any{"open_menu:tools", "new_window"}},
	}
	m.ContextMenu = &ContextMenu{Title: "Parent", AnchorX: x, AnchorY: 5, Target: CtxTargetWorkspacePill, Workspace: 3, Items: []ContextMenuItem{
		{Action: "toggle_tiling", Label: "Toggle tiling"},
		{Action: "open_menu:tools", Label: "Tools", Hint: "ctrl+b u"},
	}}
	m.ContextMenu.home()
	m.placeContextMenu(nil)
	return m
}

func submenuRowRect(t *testing.T, m *OS, i int) overlay.Rect {
	t.Helper()
	r, ok := m.ContextMenuRowRect(i)
	if !ok {
		t.Fatalf("missing row %d at depth %d", i, m.ContextMenu.depth)
	}
	return r
}

func TestContextMenuSubmenuPlacement(t *testing.T) {
	before := chromekit.CurrentLook()
	t.Cleanup(func() { chromekit.SetLook(before) })
	for _, style := range config.StylePresets {
		t.Run(style, func(t *testing.T) {
			s := config.DefaultSettings()
			s.StylePreset = style
			chromekit.SetLook(s.StyleLook())
			for _, x := range []int{2, 118} {
				m := submenuFixture(t, 120, x)
				root := m.ContextMenu
				row := submenuRowRect(t, m, 1)
				action, consumed := m.ContextMenuClick(row.X0+3, row.Y0)
				if !consumed || action != "open_menu:tools" {
					t.Fatalf("click returned %q, %v", action, consumed)
				}
				m.OpenSubmenu("tools")
				m.ClearMenuTarget()
				if got := len(m.placeContextMenu(nil)); got != 2 || root.List.Cursor != 1 {
					t.Fatalf("got %d panels and parent cursor %d", got, root.List.Cursor)
				}
				child := submenuRowRect(t, m, 0)
				if child.Y0 != row.Y0 || x == 2 && child.X0 != row.X1 || x == 118 && child.X1 != row.X0 {
					t.Fatalf("parent %v, child %v", row, child)
				}
				if action, _ := m.ContextMenuClick(row.X0+2, row.Y0-1); action != "toggle_tiling" || m.ContextMenuActive() || m.TakeMenuWorkspace() != 3 {
					t.Fatalf("click on parent ran %q on workspace %d", action, m.TakeMenuWorkspace())
				}
			}
		})
	}
}

func TestContextMenuSubmenuDepthAndFallback(t *testing.T) {
	m := submenuFixture(t, 32, 5)
	root := m.ContextMenu
	m.ContextMenuMove(1)
	for depth := 1; depth <= menuDepthMax+1; depth++ {
		if m.ContextMenuSelectedAction() != "open_menu:tools" {
			t.Fatal("missing nested menu")
		}
		m.OpenSubmenu("tools")
		m.ClearMenuTarget()
		if got := m.ContextMenu.depth; got != min(depth, menuDepthMax) {
			t.Fatalf("depth %d, got %d", depth, got)
		}
		if n := len(m.placeContextMenu(nil)); n != 1 {
			t.Fatalf("got %d panels in 32 cells", n)
		}
	}
	m.ContextMenuMove(1)
	if m.ContextMenuSelectedAction() != "new_window" || m.TakeMenuWorkspace() != 3 {
		t.Fatal("nested row lost the workspace")
	}
	m.ClearMenuTarget()
	for range menuDepthMax {
		m.ContextMenuBack(false)
	}
	if m.ContextMenu != root || root.List.Cursor != 1 {
		t.Fatal("back lost the original menu or selection")
	}
	m.ContextMenuBack(true)
	if m.ContextMenuActive() {
		t.Fatal("Escape left the root open")
	}
}

func TestContextMenuSubmenuHover(t *testing.T) {
	m := submenuFixture(t, 120, 10)
	root := m.ContextMenu
	row := submenuRowRect(t, m, 1)
	if m.ContextMenuHover(row.X0+2, row.Y0) == nil || m.ContextMenu != root || root.List.Cursor != 1 {
		t.Fatal("hover should select now and open later")
	}
	pending := root.hover
	m.ContextMenuHover(row.X0+2, row.Y0-1)
	pending.due = time.Time{}
	m.applyMenuHover(pending)
	if m.ContextMenu != root {
		t.Fatal("a stale hover opened the submenu")
	}
	m.ContextMenuHover(row.X0+2, row.Y0)
	root.hover.due = time.Time{}
	m.applyMenuHover(root.hover)
	leaf := m.ContextMenu
	if leaf == root {
		t.Fatal("hover did not open submenu")
	}
	m.placeContextMenu(nil)
	child := submenuRowRect(t, m, 1)
	m.ContextMenuHover(row.X1-2, row.Y0-1)
	crossing := leaf.hover
	if crossing == nil || m.ContextMenu != leaf {
		t.Fatal("crossing a parent row closed the submenu")
	}
	m.ContextMenuHover(child.X0+3, child.Y0)
	crossing.due = time.Time{}
	m.applyMenuHover(crossing)
	if m.ContextMenu != leaf || leaf.List.Cursor != 1 {
		t.Fatal("moving into the submenu lost the selection")
	}
	if act, ok := m.ContextMenuClick(0, 0); !ok || act != "" || m.ContextMenuActive() {
		t.Fatal("outside click did not dismiss the chain")
	}
}

func TestContextMenuSubmenuArrowKeepsHint(t *testing.T) {
	it := ContextMenuItem{Action: "open_menu:tools", Hint: "ctrl+b u"}
	for _, ascii := range []bool{true, false} {
		s := config.Settings{UseASCIIOnly: ascii}
		arrow := glyphSubmenu
		if ascii {
			arrow = ">"
		}
		if got := it.rightColumn(&s); got != "ctrl+b u  "+arrow {
			t.Errorf("right column %q", got)
		}
	}
}

func TestContextMenuMoveAndAccentChoices(t *testing.T) {
	m := ctxMenuOS(t, 120, 36)
	m.NumWorkspaces = 3
	m.Windows[1].Workspace = 2
	m.WorkspaceNames = map[int]string{1: "main", 2: "tests"}
	m.AutoTiling = false
	m.Mode = TerminalMode
	m.OpenContextMenu(6, 6)
	if a := menuActions(m.ContextMenu.Items); !a["paste_clipboard"] || !a["open_menu:accent"] {
		t.Fatalf("missing pane actions %v", a)
	}
	m.ContextMenuSelectedActionAt(t, "open_menu:move_to")
	m.OpenSubmenu("move_to")
	m.ClearMenuTarget()
	rows := m.ContextMenu.Items
	if len(rows) != 4 || rows[0].Label != "1  main" || !rows[0].Dim || !strings.Contains(rows[0].detail, "Here") || rows[1].Label != "2  tests" || rows[1].detail != "1 pane" || m.ContextMenu.List.Cursor != 1 {
		t.Fatalf("wrong workspaces %v", rows)
	}
	if len([]rune(rows[3].iconColumn(&m.Settings))) != 3 {
		t.Fatal("New workspace does not align with main")
	}
	if !m.RunPaneMenuAction(m.ContextMenuSelectedActionAt(t, moveToNew)) || m.Windows[0].Workspace != 3 {
		t.Fatal("New workspace did not move the pane to slot 3")
	}
	m.ClearMenuTarget()
	m = ctxMenuOS(t, 120, 36)
	dir, prev := t.TempDir(), sidebarStateDir
	sidebarStateDir = func() string { return dir }
	t.Cleanup(func() { sidebarStateDir = prev })
	m.OpenContextMenu(6, 6)
	m.ContextMenuSelectedActionAt(t, "open_menu:accent")
	m.OpenSubmenu("accent")
	m.ClearMenuTarget()
	if !menuActions(m.ContextMenu.Items)["set_accent"] {
		t.Fatal("full picker is missing")
	}
	m.RunPaneMenuAction(m.ContextMenuSelectedAction())
	if a, ok := m.WindowAccent("a"); !ok || a != SlotAccent(accentBrightCount) {
		t.Fatalf("accent %v, %v", a, ok)
	}
	m.RunPaneMenuAction(m.ContextMenuSelectedActionAt(t, menuAccentPrefix+"clear"))
	if _, ok := m.WindowAccent("a"); ok {
		t.Fatal("accent not cleared")
	}
}

func TestContextMenuPaneConfigKeepsExplicitRows(t *testing.T) {
	m := ctxMenuOS(t, 120, 36)
	m.AutoTiling = true
	m.UserConfig.Menus = map[string]config.MenuSpec{
		"pane":  {Remove: []string{"split_vertical"}, After: "split_horizontal", Add: []any{"open_menu:split"}},
		"split": {Title: "My tools", Items: []any{"new_window"}},
	}
	m.OpenContextMenu(6, 6)
	rows := m.ContextMenu.Items
	if len(rows) < 5 || rows[3].Label != "Split down" || rows[3].Action != "split_horizontal" || len(rows[3].children) != 0 || rows[3].Hint == "" || rows[4].Action != "open_menu:split" {
		t.Fatalf("removing Split right changed the remaining split: %v", rows)
	}
	m.ContextMenu.List.Cursor = 4
	m.ContextMenuSelectedAction()
	m.OpenSubmenu("split")
	m.ClearMenuTarget()
	if m.ContextMenu.Title != "My tools" || m.ContextMenu.Items[0].Action != "new_window" {
		t.Fatal("the configured menu did not open")
	}
	m.UserConfig.Menus["pane"] = config.MenuSpec{Items: []any{"split_vertical", "set_accent"}}
	_, rows = m.paneMenu(0)
	if len(rows) != 2 || rows[0].Action != "split_vertical" || rows[1].Action != "set_accent" {
		t.Fatalf("explicit items changed: %v", rows)
	}
}

func TestSubmenuKeepsPaneAfterReorder(t *testing.T) {
	m := ctxMenuOS(t, 120, 36)
	m.NumWorkspaces = 3
	m.OpenContextMenu(6, 6)
	m.ContextMenuSelectedActionAt(t, "open_menu:move_to")
	m.OpenSubmenu("move_to")
	m.ClearMenuTarget()
	m.Windows[0], m.Windows[1] = m.Windows[1], m.Windows[0]
	m.FocusedWindow = 1
	if !m.RunPaneMenuAction(m.ContextMenuSelectedActionAt(t, moveToNew)) {
		t.Fatal("the move did not run")
	}
	if m.Windows[1].Workspace == 1 || m.Windows[0].Workspace != 1 {
		t.Fatal("the move followed the old pane index")
	}
}

func TestSubmenuRefusesAStaleClick(t *testing.T) {
	m := ctxMenuOS(t, 120, 36)
	m.OpenContextMenu(6, 6)
	m.ContextMenuSelectedActionAt(t, "open_menu:accent")
	m.OpenSubmenu("accent")
	m.ClearMenuTarget()
	m.placeContextMenu(nil)
	row := submenuRowRect(t, m, 0)
	m.Windows[1].Minimized = false
	m.FocusedWindow = 1
	if action := m.ContextMenuSelectedAction(); action != "" {
		t.Errorf("a key selected %q after the focus changed", action)
	}
	if action, used := m.ContextMenuClick(row.X0+2, row.Y0); !used || action != "" || m.menuFrom != nil {
		t.Errorf("a stale click selected %q, used %t", action, used)
	}
}
