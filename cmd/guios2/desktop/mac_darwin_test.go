package desktop

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestMacMenu(t *testing.T) {
	cfg := config.DefaultConfig()
	m := MyGo{Config: func() *config.UserConfig { return cfg }}
	spec := BuildMenu(actions.NewRegistry())
	menu := m.macMenu(spec)
	var labels []string
	roles := map[mygo.MenuRole]string{}
	var visit func([]*mygo.MenuItem)
	visit = func(list []*mygo.MenuItem) {
		for _, it := range list {
			roles[it.Role] = it.Accelerator
			visit(it.Submenu)
		}
	}
	visit(menu.Items())
	for _, it := range menu.Items() {
		labels = append(labels, it.Label)
	}
	if !slices.Equal(labels, []string{"guios", "Session", "Edit", "View", "Pane", "Layout", "Workspace", "Window", "Help"}) {
		t.Errorf("menu order %q", labels)
	}
	for role, want := range map[mygo.MenuRole]string{mygo.RoleHide: "Cmd+H", mygo.RoleMinimize: "CmdOrCtrl+M", mygo.RoleToggleFullScreen: "Ctrl+Cmd+F", mygo.RoleUndo: "CmdOrCtrl+Z", mygo.RoleSelectAll: "CmdOrCtrl+A", mygo.RoleCut: "CmdOrCtrl+X"} {
		if got := roles[role]; got != want {
			t.Errorf("%s has %q, want %q", role, got, want)
		}
	}
	for id, want := range map[string]string{"settings.open": "Super+,", "pane.close": "Super+W", "app.quit": "Super+Q", "session.next": "Shift+Super+]", "session.previous": "Shift+Super+["} {
		if it := menu.ItemByID(id); it == nil || it.Accelerator != want {
			t.Errorf("%s wants %q, got %+v", id, want, it)
		}
	}
	for id, role := range map[string]mygo.MenuRole{"gui_copy": mygo.RoleCopy, "gui_paste": mygo.RolePaste} {
		if it := menu.ItemByID(id); it.Role != role || it.Click != nil {
			t.Errorf("%s bypasses the first responder", id)
		}
	}
	cfg.Keybindings.GUI["next_session"] = []string{"cmd+k"}
	if got := m.macMenu(spec).ItemByID("session.next").Accelerator; got != "Super+K" {
		t.Errorf("updated shortcut %q", got)
	}
}
