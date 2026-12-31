package desktop

import (
	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func (m MyGo) macMenu(spec MenuSpec) *mygo.Menu {
	cfg := config.DefaultConfig()
	if m.Config != nil {
		cfg = m.Config()
	}
	sections := map[string]*mygo.MenuItem{}
	items := map[string]*mygo.MenuItem{}
	var index func([]*mygo.MenuItem)
	index = func(list []*mygo.MenuItem) {
		for _, it := range list {
			if it.ID != "" {
				items[it.ID] = it
			}
			index(it.Submenu)
		}
	}
	for _, s := range spec.Sections {
		menu := &mygo.MenuItem{Label: s.Title, Submenu: toMyGoItems(s.Items)}
		sections[s.Title] = menu
		index(menu.Submenu)
	}
	for _, id := range []string{"settings.open", "session.previous", "session.next", "pane.close", "gui_copy", "gui_paste", "app.quit"} {
		action := config.GUIMenuIDs()[id]
		if action == "" {
			action = id
		}
		if id == "app.quit" {
			action = "gui_quit"
		}
		if items[id] == nil {
			items[id] = &mygo.MenuItem{ID: id, Label: actions.TitleOf(id)}
		}
		for _, key := range cfg.Keybindings.GUI[action] {
			if acc := actions.Accelerator(key); acc != "" {
				items[id].Accelerator = acc
				break
			}
		}
	}
	items["settings.open"].Label = "Settings…"
	items["app.quitAll"].Label = items["app.quitAll"].Label + "…"
	app := &mygo.MenuItem{Role: mygo.RoleAppMenu, Label: "guios", Submenu: []*mygo.MenuItem{
		{Role: mygo.RoleAbout, Label: "About guios"}, mygo.Separator(),
		items["settings.open"], items["cli.install"], mygo.Separator(),
		{Role: mygo.RoleServices, Submenu: []*mygo.MenuItem{}}, mygo.Separator(),
		{Role: mygo.RoleHide, Label: "Hide guios"}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide}, mygo.Separator(),
		items["app.quitAll"], mygo.Separator(), items["app.quit"],
	}}
	closePane := items["pane.close"]
	run := closePane.Click
	closePane.Click = func(it *mygo.MenuItem, win *mygo.Window) {
		if win == nil {
			return
		}
		if win != m.Main || m.HasPane != nil && !m.HasPane() {
			win.Close()
			return
		}
		run(it, win)
	}
	edit := sections["Edit"]
	edit.Role = mygo.RoleEditMenu
	for id, role := range map[string]mygo.MenuRole{"gui_copy": mygo.RoleCopy, "gui_paste": mygo.RolePaste} {
		items[id].Role = role
		items[id].Click = nil
	}
	edit.Submenu = []*mygo.MenuItem{
		{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo}, mygo.Separator(),
		{Role: mygo.RoleCut}, items["gui_copy"], items["gui_paste"], {Role: mygo.RoleSelectAll}, mygo.Separator(),
		items["choose_buffer"], items["gui_copy_mode"], mygo.Separator(), items["find.open"], items["find.next"], items["find.previous"],
	}
	view := sections["View"]
	view.Role = mygo.RoleViewMenu
	var kept, help []*mygo.MenuItem
	for _, it := range view.Submenu {
		switch it.ID {
		case "learn.tour", "learn.tutor", "help.keys":
			help = append(help, it)
		default:
			kept = append(kept, it)
		}
	}
	view.Submenu = append(kept, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleToggleFullScreen})
	return mygo.NewMenu([]*mygo.MenuItem{
		app, sections["Session"], edit, view, sections["Pane"], sections["Layout"], sections["Workspace"],
		{Role: mygo.RoleWindowMenu}, {Role: mygo.RoleHelp, Submenu: help},
	})
}
