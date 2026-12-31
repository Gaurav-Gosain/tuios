package menus

import (
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/accent"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Pane is what the menu of a pane needs.
type Pane struct {
	// Run runs an entry on the pane, Runs tells whether something runs it,
	// and Key gives the key the user presses for it.
	Run  func(id string)
	Runs func(id string) bool
	Key  func(id string) string
	// Selection, Tiling and Scratch are the state of the pane that turns a
	// row off, as the terminal client does.
	Selection, Tiling, Scratch bool
	// Accent is the pane's color and Theme the theme the swatches come from.
	Accent, Theme string
	SetAccent     func(name string)
	// Workspaces are the workspaces with panes, Shown the one on screen, and
	// Send sends the pane to one, 0 for a new one.
	Workspaces []proto.Workspace
	Shown      int
	Send       func(n int)
}

// PaneMenu returns the build function of a pane's menu: the rows of the
// terminal client's pane menu, in its order.
func PaneMenu(pane func() Pane) func(*ui.Menu) {
	return menu.Of(func(m *ui.Menu) {
		p := pane()
		row := func(id string, off bool) *ui.MenuItem {
			it := m.Item(actions.LabelOf(id)).Disabled(off || !p.Runs(id)).OnClick(func() { p.Run(id) })
			if k := p.Key(id); k != "" {
				it.Trailing(k)
			}
			return it
		}
		row("gui_copy", !p.Selection)
		row("gui_paste", false)
		m.Separator()
		row("pane.split.right", !p.Tiling)
		row("pane.split.down", !p.Tiling)
		m.Separator()
		row("prefix_rename_window", false)
		accent.Submenu(m, p.Theme, p.Accent, p.SetAccent)
		moveTo(m, p)
		row("pane.zoom", false)
		row("screenshot_window", false)
		row("minimize_prefix_focused", p.Scratch)
		row("pane.close", false).Danger()
	})
}

func moveTo(m *ui.Menu, p Pane) {
	if p.Scratch {
		m.Item("Move to").Disabled(true)
		return
	}
	m.Submenu("Move to", func(m *ui.Menu) {
		free := 0
		used := map[int]bool{}
		for _, w := range p.Workspaces {
			used[w.N] = true
			label := strconv.Itoa(w.N)
			if w.Name != "" {
				label += "  " + w.Name
			}
			count := strconv.Itoa(w.Panes) + " panes"
			if w.Panes == 1 {
				count = "1 pane"
			}
			if w.N == p.Shown {
				count = "Here · " + count
			}
			m.Item(label).Trailing(count).Disabled(w.N == p.Shown).OnClick(func() { p.Send(w.N) })
		}
		for n := 1; n <= 9 && free == 0; n++ {
			if !used[n] {
				free = n
			}
		}
		m.Separator()
		m.Item("New workspace").Disabled(free == 0).OnClick(func() { p.Send(free) })
	})
}
