package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestHeldKeysComeBeforeLaterKeys(t *testing.T) {
	m := sidebarTestOS(t, 120, 40, "left")
	var got string
	prev := getInputHandler()
	t.Cleanup(func() { SetInputHandler(prev) })
	SetInputHandler(func(msg tea.Msg, m *OS) (tea.Model, tea.Cmd) {
		switch msg := msg.(type) {
		case tea.KeyPressMsg:
			got += msg.Text
		case tea.PasteMsg:
			got += msg.Content
		}
		return m, nil
	})
	m.beginSwitch("build", "two")
	m.QueueSwitchInput(tea.KeyPressMsg{Code: 'a', Text: "a"})
	m.QueueSwitchInput(tea.PasteMsg{Content: "b"})
	m.endSwitch(true)
	m.takeSwitchKeys()
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if got != "abc" {
		t.Fatalf("The session got %q. Expected abc.", got)
	}
}
