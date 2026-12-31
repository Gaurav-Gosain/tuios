package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/scrollback"
)

func TestScrollbackClickRequiresVisibleOutput(t *testing.T) {
	b := scrollback.NewBrowser([]scrollback.CommandBlock{{Command: "first", Output: "one"}, {Command: "second", Output: "two"}})
	b.LayoutLeftW, b.LayoutRightW, b.LayoutPaneH = 18, 53, 16
	o := &app.OS{Width: 80, Height: 24, ShowScrollbackBrowser: true, ScrollbackBrowser: b}
	click := func(y int) {
		handleScrollbackBrowserMouseClick(tea.MouseClickMsg{X: 25, Y: y, Button: tea.MouseLeft}, o)
	}
	b.SearchActive = true
	click(5)
	if b.OutputMode {
		t.Fatal("The click started copy mode during the search.")
	}
	b.SearchActive, b.ShowHelp = false, true
	click(5)
	if b.OutputMode {
		t.Fatal("The click reached the output behind help.")
	}
	b.ShowHelp = false
	click(21)
	if b.OutputMode {
		t.Fatal("The footer started copy mode.")
	}
	click(5)
	if !b.OutputMode {
		t.Fatal("The output did not start copy mode.")
	}
}
