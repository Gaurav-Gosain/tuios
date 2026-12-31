package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestUndoFileEditBeforeEarlierReset(t *testing.T) {
	m := searchOS(t)
	m.UserConfig.Files.Open = []config.FileOpenRule{
		{Match: "*.pdf", Command: []string{"pdf-view"}},
		{Match: "*.txt", Command: []string{"text-view"}},
	}
	k, ok := config.LookupFileKey("files.open")
	if !ok {
		t.Fatal("Missing files.open")
	}
	m.tablesRows(k, k.Path)[0].activate(m)
	m.SettingsResetSelected()
	m.SettingsBack()
	m.tablesRows(k, k.Path)[1].activate(m)
	m.SettingsBeginEdit()
	m.settingsEdit.Set("*.md")
	m.SettingsEditCommit()
	rules := m.UserConfig.Files.Open
	if rules[0].Match != "" || rules[1].Match != "*.md" {
		t.Fatalf("The edits did not take effect. Got %v", rules)
	}
	m.SettingsUndo()
	if rules[0].Match != "" || rules[1].Match != "*.txt" {
		t.Fatalf("Undo changed the wrong rule. Got %v", rules)
	}
	m.SettingsUndo()
	if rules[0].Match != "*.pdf" {
		t.Fatalf("The second undo lost the reset. Got %v", rules)
	}
}
