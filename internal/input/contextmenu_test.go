package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func ctxOS(t *testing.T) *app.OS {
	t.Helper()
	cfg := config.DefaultConfig()
	o := app.NewOS(app.OSOptions{
		UserConfig:      cfg,
		KeybindRegistry: config.NewKeybindRegistry(cfg),
	})
	o.Width, o.Height = 120, 40
	o.EffectiveWidth, o.EffectiveHeight = 120, 40
	o.Windows = []*terminal.Window{
		{ID: "a", CustomName: "editor", X: 0, Y: 0, Width: 60, Height: 30, Workspace: 1},
		{ID: "b", CustomName: "logs", Width: 20, Height: 10, Workspace: 1, Minimized: true},
	}
	o.CurrentWorkspace, o.FocusedWindow = 1, 0
	return o
}

var ctxMenuAnchors = []struct {
	name string
	x, y int
}{
	{"pane inside", 5, 5},
	{"pane top row", 5, 0},
	{"desktop", 100, 20},
	{"dock", 1, 39},
}

// TestContextMenuActionsAreRegistered checks that the shipped rows open a
// submenu or have an action in the registry.
func TestContextMenuActionsAreRegistered(t *testing.T) {
	o := ctxOS(t)
	o.AutoTiling = true
	dispatcher := GetDispatcher()

	seen := 0
	for _, a := range ctxMenuAnchors {
		o.OpenContextMenu(a.x, a.y)
		if o.ContextMenu == nil {
			t.Fatalf("%s: no menu opened at (%d,%d)", a.name, a.x, a.y)
		}
		for i, it := range o.ContextMenu.Items {
			if it.Sep || it.Action == "" {
				continue
			}
			seen++
			if name, ok := config.MenuNameOf(it.Action); ok {
				root := o.ContextMenu
				root.List.Cursor = i
				runContextMenuAction(o.ContextMenuSelectedAction(), o)
				if o.ContextMenu == root || o.ContextMenu == nil || len(o.ContextMenu.Items) == 0 {
					t.Fatalf("the %s submenu did not open", name)
				}
				o.ContextMenuBack(false)
				continue
			}
			if !dispatcher.HasAction(it.Action) {
				t.Errorf("%s: row %q names action %q, which the dispatcher does not have; "+
					"clicking it would do nothing", a.name, it.Label, it.Action)
			}
			if _, ok := config.ActionDescriptions()[it.Action]; !ok {
				t.Errorf("%s: row %q names action %q, which has no description in the registry",
					a.name, it.Label, it.Action)
			}
		}
		o.CloseContextMenu()
	}
	if seen == 0 {
		t.Fatal("no menu rows were checked; the menus are empty")
	}
}

func TestContextMenuMoveToNamedWorkspace(t *testing.T) {
	o := ctxOS(t)
	o.Mode = app.WindowManagementMode
	o.AutoTiling = false
	o.Windows[1].Workspace = 2
	o.WorkspaceNames = map[int]string{2: "tests"}
	o.OpenContextMenu(6, 6)
	key := func(code rune) { handleContextMenuKey(tea.KeyPressMsg{Code: code}, o) }
	key(tea.KeyDown)
	key(tea.KeyDown)
	key(tea.KeyEnter)
	if o.ContextMenu == nil || o.ContextMenu.Title != "Move to" {
		t.Fatal("Enter did not open Move to")
	}
	key(tea.KeyRight)
	if o.ContextMenu == nil || o.Windows[0].Workspace != 1 {
		t.Fatal("Right activated a workspace")
	}
	key(tea.KeyEnter)
	if o.ContextMenu != nil || o.Windows[0].Workspace != 2 || o.CurrentWorkspace != 1 {
		t.Fatal("Enter did not send the pane to tests")
	}
}
