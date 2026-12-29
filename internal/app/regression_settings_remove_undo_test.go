package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestUndoAfterRemovingAFileRule(t *testing.T) {
	m := searchOS(t)
	m.UserConfig.Files.Open = []config.FileOpenRule{
		{Match: "*.pdf", Command: []string{"pdf", "{path}"}},
		{Match: "*.png", Command: []string{"image", "{path}"}},
		{Match: "*.txt", Command: []string{"text", "{path}"}},
	}
	k, ok := config.LookupFileKey("files.open")
	if !ok {
		t.Fatal("The file rules have no editor.")
	}
	m.tablesRows(k, k.Path)[0].activate(m)
	if item, ok := m.settingsSelectedItem(); !ok || item.Path != "files.open.0.match" {
		t.Fatal("The editor did not select the first pattern.")
	}
	m.SettingsResetSelected()
	if m.UserConfig.Files.Open[0].Match != "" || len(m.settingsUndo) != 1 {
		t.Fatal("The reset did not save the first pattern for undo.")
	}
	m.settingsUndo = append([]settingsUndoEntry{{path: "files.open.1.match"}}, m.settingsUndo...)
	m.settingsList.Cursor = len(m.settingsCurrentItems()) - 1
	m.SettingsActivate()
	if len(m.settingsUndo) != 0 {
		t.Error("Undo still contains a deleted or shifted rule.")
	}
	m.SettingsUndo()
	if rules := m.UserConfig.Files.Open; len(rules) != 2 || rules[0].Match != "*.png" || rules[1].Match != "*.txt" {
		t.Fatalf("Undo changed a surviving rule. The rules are %v.", rules)
	}
	m.settingsUndo = []settingsUndoEntry{{path: "appearance.zoom_size"}, {path: "files.open.0.match"}, {path: "files.open.1.match"}}
	m.removeEntryItem("files.open.1").activate(m)
	if len(m.settingsUndo) != 2 || m.settingsUndo[0].path != "appearance.zoom_size" || m.settingsUndo[1].path != "files.open.0.match" {
		t.Fatal("Removing the second rule must keep undo for the first rule and the zoom setting.")
	}
	m.UserConfig.Menus = map[string]config.MenuSpec{"1": {Title: "Files"}, "2": {Title: "Edit"}}
	m.settingsUndo = []settingsUndoEntry{{path: "menus.1.title"}, {path: "menus.2.title"}}
	m.removeEntryItem("menus.1").activate(m)
	if len(m.settingsUndo) != 1 || m.settingsUndo[0].path != "menus.2.title" {
		t.Fatal("Removing a named menu changed undo for another menu.")
	}
}
